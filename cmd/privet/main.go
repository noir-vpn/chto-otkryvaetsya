// privet: шлёт один TLS ClientHello и смотрит, пришёл ли ответ. Дальше рукопожатия не идёт (кроме вариантов с +full).
// Замеряет, какие приветствия перестаёт пропускать фильтр на пути, после какой попытки и на сколько.
//
//	privet ja4 [имя]                             все варианты: размер и отпечаток JA4
//	privet run [-t] [-p socks:порт] [-sni имя] [-o журнал.jsonl] файл|-    задания, по одному на строку, все сразу; -t готовая таблица
//
// Строка задания: метка<TAB>адрес:порт<TAB>шаг шаг ...[<TAB>имя SNI]
// Шаг: вариант[*попыток][@пауза_с][!|?][^имя][:порт]; «!» прекратить шаг на первой тишине, «?» на первом ответе; wait@200 просто ждать.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
)

const readTimeout = 8 * time.Second

func dial(proxy, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: readTimeout}
	if proxy == "" {
		return d.Dial("tcp", addr)
	}
	c, err := d.Dial("tcp", proxy)
	if err != nil {
		return nil, err
	}
	h, ps, _ := net.SplitHostPort(addr)
	p, _ := strconv.Atoi(ps)
	c.SetDeadline(time.Now().Add(12 * time.Second))
	c.Write([]byte{5, 1, 0})
	b := make([]byte, 2)
	if _, err = io.ReadFull(c, b); err != nil {
		return nil, err
	}
	r := append([]byte{5, 1, 0, 3, byte(len(h))}, h...)
	c.Write(append(r, byte(p>>8), byte(p)))
	b = make([]byte, 10)
	if _, err = io.ReadFull(c, b); err != nil {
		return nil, err
	}
	if b[1] != 0 {
		return nil, fmt.Errorf("socks rep=%d", b[1])
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

// Итог одной попытки: ok (ServerHello), alert, http (ответ открытым текстом на порту 80), тишина, обрыв, нет-tcp.
func classify(b []byte, err error) string {
	if len(b) >= 5 {
		switch {
		case b[0] == 0x16:
			return "ok"
		case b[0] == 0x15:
			return "alert"
		case strings.HasPrefix(string(b), "HTTP/"):
			return "http"
		case strings.HasPrefix(string(b), "SSH-"):
			return "ssh"
		}
		return fmt.Sprintf("?%x", b)
	}
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		return "тишина"
	}
	return "обрыв"
}

func try(proxy, addr, variant, sni string) (string, time.Duration) {
	c, err := dial(proxy, addr)
	if err != nil {
		return "нет-tcp", 0
	}
	defer c.Close()
	t := time.Now()
	c.SetDeadline(t.Add(readTimeout))
	if v, full := strings.CutSuffix(variant, "+full"); full {
		return tryFull(c, v, sni), time.Since(t)
	}
	c.Write(build(variant, sni))
	b := make([]byte, 6)
	n, err := io.ReadFull(c, b)
	return classify(b[:n], err), time.Since(t)
}

// tryFull доводит рукопожатие до конца, шлёт запрос и ждёт первые байты ответа. Отпечаток td берётся снятием с наших же байтов.
func tryFull(c net.Conn, v, sni string) string {
	cfg := &utls.Config{ServerName: sni, InsecureSkipVerify: true}
	var u *utls.UConn
	if id, ok := browsers[v]; ok {
		u = utls.UClient(c, cfg, id)
	} else {
		f := &utls.Fingerprinter{AllowBluntMimicry: true}
		spec, err := f.FingerprintClientHello(build(v, sni))
		if err != nil {
			return "ошибка-отпечатка"
		}
		u = utls.UClient(c, cfg, utls.HelloCustom)
		if err = u.ApplyPreset(spec); err != nil {
			return "ошибка-отпечатка"
		}
	}
	if err := u.Handshake(); err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return "тишина"
		}
		return "сбой:" + strings.ReplaceAll(err.Error(), " ", "_")
	}
	if u.ConnectionState().NegotiatedProtocol == "h2" {
		u.Write([]byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n\x00\x00\x00\x04\x00\x00\x00\x00\x00"))
	} else {
		fmt.Fprintf(u, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", sni)
	}
	b := make([]byte, 256)
	n, err := u.Read(b)
	if n > 0 {
		return "ok"
	}
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		return "тишина"
	}
	return "обрыв"
}

type event struct {
	T, Label, Addr, Variant, SNI, Res string
	N, Ms                             int
	Sec                               int // секунд от начала задания
}

var stepRe = regexp.MustCompile(`^([a-z0-9+-]+)(?:\*(\d+))?(?:@(\d+))?([!?])?(?:\^([A-Za-z0-9.-]+))?(?::(\d+))?$`)

type stepRes struct {
	Variant, Name, Port string
	Res                 []string
}

type jobRes struct {
	Label, Addr, Text string
	Steps             []stepRes
}

func runJob(proxy, sni, line string, log func(event)) jobRes {
	f := strings.Split(line, "\t")
	if len(f) < 3 {
		return jobRes{Text: "плохая строка: " + line}
	}
	var steps []stepRes
	host, port, _ := net.SplitHostPort(f[1])
	if len(f) > 3 && f[3] != "" {
		sni = f[3]
	}
	t0 := time.Now()
	var out []string
	for _, st := range strings.Fields(f[2]) {
		m := stepRe.FindStringSubmatch(st)
		if m == nil {
			return jobRes{Text: "плохой шаг: " + st}
		}
		n, pause := 1, 4
		if m[2] != "" {
			n, _ = strconv.Atoi(m[2])
		}
		if m[3] != "" {
			pause, _ = strconv.Atoi(m[3])
		}
		if m[1] == "wait" {
			time.Sleep(time.Duration(pause) * time.Second)
			continue
		}
		name, p := sni, port
		if m[5] != "" {
			name = m[5]
		}
		if m[6] != "" {
			p = m[6]
		}
		var res []string
		for i := 1; i <= n; i++ {
			begin := time.Now()
			r, el := try(proxy, net.JoinHostPort(host, p), m[1], name)
			sec := int(begin.Sub(t0).Seconds())
			log(event{begin.Format("15:04:05"), f[0], net.JoinHostPort(host, p), m[1], name, r, i, int(el.Milliseconds()), sec})
			res = append(res, r)
			silent := r == "тишина" || r == "нет-tcp" || r == "обрыв"
			if (m[4] == "!" && silent) || (m[4] == "?" && !silent) {
				break
			}
			// пауза между НАЧАЛАМИ попыток, чтобы окно счётчика не зависело от задержки сервера; после тишины хотя бы секунда
			if d := time.Duration(pause)*time.Second - time.Since(begin); d > 0 {
				time.Sleep(d)
			} else {
				time.Sleep(time.Second)
			}
		}
		steps = append(steps, stepRes{m[1], name, p, res})
		tag := m[1]
		if m[5] != "" {
			tag += "^" + m[5]
		}
		if m[6] != "" {
			tag += ":" + m[6]
		}
		if pause != 4 && n > 1 {
			tag += "@" + strconv.Itoa(pause) + "с"
		}
		out = append(out, tag+" "+squeeze(res)+fmt.Sprintf(" [%dс]", int(time.Since(t0).Seconds())))
	}
	return jobRes{f[0], f[1], fmt.Sprintf("%-22s %-21s %s", f[0], f[1], strings.Join(out, " | ")), steps}
}

func lead(r []string) (k int) {
	for k < len(r) && r[k] == "ok" {
		k++
	}
	return
}

// table печатает готовую таблицу для комментария: задания вида «go вариант*N td*7!», где последний шаг проверяет,
// что фильтр на этом адресе вообще включён (иначе «прошло» ничего не доказывает).
func table(rs []jobRes) {
	fmt.Println("\n| ClientHello | JA4 | bytes | answered in a row | current TDLib hello right after it, same IP:port |")
	fmt.Println("|---|---|---|---|---|")
	for _, r := range rs {
		if len(r.Steps) < 3 || r.Steps[1].Port != "443" { // строки проверки охвата печатаются выше, в таблицу вариантов не идут
			continue
		}
		base, main, ctl := r.Steps[0], r.Steps[1], r.Steps[2]
		h := build(strings.TrimSuffix(main.Variant, "+full"), main.Name)
		row := func(a, b string) {
			fmt.Printf("| %s | `%s` | %d | %s | %s |\n", main.Variant, ja4(h), len(h), a, b)
		}
		k, n := lead(main.Res), len(main.Res)
		switch {
		case lead(base.Res) == 0:
			row("address did not answer at all: "+base.Res[0], "no conclusion")
		case k < n:
			row(fmt.Sprintf("%d, then silence", k), "blocked already")
		case lead(ctl.Res) == len(ctl.Res):
			row(fmt.Sprintf("%d of %d", k, n), "not blocked: this address is not filtered, no conclusion")
		default:
			row(fmt.Sprintf("%d of %d", k, n), fmt.Sprintf("silence after %d", lead(ctl.Res)))
		}
	}
}

func squeeze(r []string) string {
	var o []string
	for i := 0; i < len(r); {
		j := i
		for j < len(r) && r[j] == r[i] {
			j++
		}
		o = append(o, fmt.Sprintf("%s×%d", r[i], j-i))
		i = j
	}
	return strings.Join(o, ",")
}

var allVariants = []string{"td", "td-old", "td-nomldsa", "td-nosct", "td-etm", "td-psk", "td-x25519", "td-http11", "td-rand", "td-darwin", "td-darwin", "td-darwin", "td-darwin",
	"chrome155", "chrome133", "chrome131", "chrome120", "firefox148", "firefox120", "safari26", "safari16", "ios14", "go"}

func main() {
	a := os.Args[1:]
	if len(a) == 0 {
		fmt.Println("hello ja4 [имя] | hello run [-t] [-p socks] [-sni имя] [-o журнал] файл|-")
		return
	}
	sni, proxy, logf, wantTable := "apps.testrun.org", "", "", false
	switch a[0] {
	case "ja4":
		if len(a) > 1 {
			sni = a[1]
		}
		seen := map[string]bool{}
		for _, v := range allVariants {
			h := build(v, sni)
			j := ja4(h)
			if !seen[v+j] {
				fmt.Printf("%-11s %5d Б  %s\n", v, len(h), j)
			}
			seen[v+j] = true
		}
	case "run":
		a = a[1:]
		for len(a) > 1 && a[0][0] == '-' && len(a[0]) > 1 {
			if a[0] == "-t" {
				wantTable, a = true, a[1:]
				continue
			}
			switch a[0] {
			case "-p":
				proxy = a[1]
			case "-sni":
				sni = a[1]
			case "-o":
				logf = a[1]
			}
			a = a[2:]
		}
		in := os.Stdin
		if a[0] != "-" {
			f, err := os.Open(a[0])
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			in = f
		}
		var mu sync.Mutex
		var lw io.Writer = io.Discard
		if logf != "" {
			f, err := os.OpenFile(logf, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			lw = f
		}
		log := func(e event) {
			b, _ := json.Marshal(e)
			mu.Lock()
			fmt.Fprintf(lw, "%s\n", b)
			mu.Unlock()
		}
		var wg sync.WaitGroup
		var results []jobRes
		sc := bufio.NewScanner(in)
		for i := 0; sc.Scan(); i++ {
			line := strings.TrimSpace(sc.Text())
			if line == "" || line[0] == '#' {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Duration(i%16) * 250 * time.Millisecond) // не залпом
				r := runJob(proxy, sni, line, log)
				mu.Lock()
				fmt.Println(r.Text)
				results = append(results, r)
				mu.Unlock()
			}()
		}
		wg.Wait()
		if wantTable {
			sort.Slice(results, func(i, j int) bool { return results[i].Label < results[j].Label })
			table(results)
		}
	}
}
