// proba: открывает сайты так, как это делает браузер, и смотрит, что дошло.
//
// Один и тот же список прогоняется дважды: через линию в России и из-за границы. Вывод делает `svod`, сравнивая оба.
//
//	proba -in domains.txt -out home.jsonl -socks 127.0.0.1:18096 -ecs 203.0.113.0/24
//	proba -in domains.txt -out abroad.jsonl
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	utls "github.com/refraction-networking/utls"
)

const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36"

// Result: что случилось с одним сайтом за одну попытку.
type Result struct {
	Domain string `json:"d"`
	Host   string `json:"host,omitempty"` // куда привели переадресации
	IP     string `json:"ip,omitempty"`
	State  string `json:"s"`              // ok | cut | tls | tcp | http | dns
	Err    string `json:"err,omitempty"`  // timeout | reset | eof | …
	Code   int    `json:"code,omitempty"` // ответ сервера
	Raw    int64  `json:"raw,omitempty"`  // байт с сервера по одному соединению, вместе с рукопожатием
	Reqs   int    `json:"n,omitempty"`    // запросов по этому соединению
	Ms     int64  `json:"ms,omitempty"`
	Mark   string `json:"mark,omitempty"`  // страница сама говорит, что страна закрыта
	Robot  bool   `json:"robot,omitempty"` // вместо страницы проверка «я не робот»
	script string // большой файл этой проверки: лежит на том же адресе, по нему виден обрыв
}

var (
	socks   = flag.String("socks", "", "SOCKS5 host:port; пусто: напрямую")
	in      = flag.String("in", "", "список доменов")
	out     = flag.String("out", "", "куда писать jsonl")
	workers = flag.Int("w", 48, "сколько сайтов сразу")
	ecs     = flag.String("ecs", "", "подсеть для DNS, чтобы адреса CDN были те же, что у жителя")
	want    = flag.Int64("want", 70_000, "сколько байт набрать по одному соединению")
	dns     = flag.String("dns", "https://dns.google/resolve", "откуда брать адреса (DNS в JSON)")
	relay   = flag.String("relay", "", "режим справочной: слушать здесь и отвечать адресами из dns.google (нужна там, где сам Google DNS закрыт)")
	quiet   = 7 * time.Second // столько молчания считаем обрывом
)

var doh = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 64, ForceAttemptHTTP2: true}}

func resolve(name string) (string, error) {
	u := *dns + "?type=A&name=" + url.QueryEscape(name)
	if *ecs != "" {
		u += "&edns_client_subnet=" + url.QueryEscape(*ecs)
	}
	var err error
	for i := 0; i < 3; i++ {
		var r *http.Response
		if r, err = doh.Get(u); err != nil {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		var a struct {
			Status int
			Answer []struct {
				Type int
				Data string
			}
		}
		err = json.NewDecoder(r.Body).Decode(&a)
		r.Body.Close()
		if err != nil {
			continue
		}
		for _, x := range a.Answer {
			if x.Type != 1 {
				continue
			}
			if ip := net.ParseIP(x.Data); ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
				return "", errors.New("адрес не публичный") // чужую домашнюю сеть не трогаем
			}
			return x.Data, nil
		}
		return "", errors.New("нет адреса")
	}
	return "", err
}

// serve: справочная адресов. Проба работает на роутере в России, а адреса ей подсказывает машина за границей.
func serve() {
	var mu sync.Mutex
	seen := map[string][]byte{}
	http.HandleFunc("/resolve", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.RawQuery
		mu.Lock()
		b := seen[q]
		mu.Unlock()
		if b == nil {
			resp, err := doh.Get("https://dns.google/resolve?" + q)
			if err != nil {
				http.Error(w, err.Error(), 502)
				return
			}
			b, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<16))
			resp.Body.Close()
			mu.Lock()
			seen[q] = b
			mu.Unlock()
		}
		w.Write(b)
	})
	fmt.Fprintln(os.Stderr, http.ListenAndServe(*relay, nil))
}

func dial(ip string) (net.Conn, error) {
	d := net.Dialer{Timeout: 9 * time.Second}
	if *socks == "" {
		c, err := d.Dial("tcp", ip+":443")
		if t, ok := c.(*net.TCPConn); ok {
			t.SetLinger(0) // замолчавшие соединения не копим
		}
		return c, err
	}
	c, err := d.Dial("tcp", *socks)
	if err != nil {
		return nil, fmt.Errorf("прокси: %w", err)
	}
	c.SetDeadline(time.Now().Add(9 * time.Second))
	a := net.ParseIP(ip).To4()
	c.Write([]byte{5, 1, 0})
	b := make([]byte, 10)
	if _, err = io.ReadFull(c, b[:2]); err == nil {
		c.Write([]byte{5, 1, 0, 1, a[0], a[1], a[2], a[3], 1, 0xbb})
		_, err = io.ReadFull(c, b)
	}
	if err == nil && b[1] != 0 {
		err = errors.New("отказ")
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

// counted считает байты от сервера и сам двигает срок молчания.
type counted struct {
	net.Conn
	n   atomic.Int64
	end time.Time
}

func (c *counted) Read(b []byte) (int, error) {
	t := time.Now().Add(quiet)
	if t.After(c.end) {
		t = c.end
	}
	c.Conn.SetReadDeadline(t)
	n, err := c.Conn.Read(b)
	c.n.Add(int64(n))
	return n, err
}

func why(err error) string {
	var ne net.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case strings.Contains(err.Error(), "reset"), strings.Contains(err.Error(), "closed"):
		return "reset"
	}
	s := err.Error()
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

func hello(c net.Conn, host string) (*utls.UConn, error) {
	spec, err := utls.UTLSIdToSpec(utls.HelloChrome_133)
	if err != nil {
		return nil, err
	}
	var ext []utls.TLSExtension
	for _, e := range spec.Extensions {
		switch x := e.(type) {
		case *utls.ALPNExtension:
			x.AlpnProtocols = []string{"http/1.1"}
		case *utls.ApplicationSettingsExtension, *utls.ApplicationSettingsExtensionNew:
			continue
		}
		ext = append(ext, e)
	}
	spec.Extensions = ext
	u := utls.UClient(c, &utls.Config{ServerName: host, InsecureSkipVerify: true}, utls.HelloCustom)
	if err = u.ApplyPreset(&spec); err != nil {
		return nil, err
	}
	return u, u.Handshake()
}

var marks = []string{
	"configured to block access from your country", "not available in your country", "not available in your region",
	"unavailable in your region", "unavailable in your country", "unsupported_country", "access from your country", "blocked in your country",
	"not available in russia", "russian federation", "error 1009", "sanction", "location is not supported", "недоступен в вашем регионе",
}

var big = regexp.MustCompile(`cdn-cgi/challenge-platform[^"'\\ ]*orchestrate[^"'\\ ]*`)

var robots = []string{"just a moment...", "/cdn-cgi/challenge-platform/", "captcha-delivery.com", "px-captcha", "awswafcookiedomainlist", "g-recaptcha", "h-captcha"}

// robot: сервер отвечает не отказом, а проверкой браузера. Человек её проходит, поэтому это не «закрыто для России».
func robot(h http.Header, l []byte) bool {
	if h.Get("Cf-Mitigated") == "challenge" || strings.Contains(h.Get("X-Amzn-Waf-Action"), "a") || h.Get("X-Datadome") != "" {
		return true
	}
	for _, m := range robots {
		if bytes.Contains(l, []byte(m)) {
			return true
		}
	}
	return false
}

// text: тело ответа без сжатия и в нижнем регистре, не больше 200 КБ.
func text(b []byte) []byte {
	if len(b) > 1 && b[0] == 0x1f && b[1] == 0x8b {
		if z, err := gzip.NewReader(bytes.NewReader(b)); err == nil {
			b, _ = io.ReadAll(io.LimitReader(z, 200_000))
		}
	}
	if len(b) > 200_000 {
		b = b[:200_000]
	}
	return bytes.ToLower(b)
}

func mark(l []byte) string {
	for _, m := range marks {
		if bytes.Contains(l, []byte(m)) {
			return m
		}
	}
	return ""
}

// visit открывает один адрес. next: куда переадресовали.
func visit(host, path string, r *Result) (next string) {
	r.Host, r.State, r.Err, r.Code, r.Raw, r.Reqs, r.Mark, r.Robot = host, "", "", 0, 0, 0, "", false
	ip, err := resolve(host)
	if err != nil {
		r.State, r.Err = "dns", why(err)
		return
	}
	r.IP = ip
	t0 := time.Now()
	defer func() { r.Ms = time.Since(t0).Milliseconds() }()
	raw, err := dial(ip)
	if err != nil {
		r.State, r.Err = "tcp", why(err)
		return
	}
	c := &counted{Conn: raw, end: time.Now().Add(28 * time.Second)}
	defer c.Close()
	u, err := hello(c, host)
	if err != nil {
		r.State, r.Err, r.Raw = "tls", why(err), c.n.Load()
		return
	}
	br := bufio.NewReader(u)
	paths := []string{path, "/favicon.ico", "/robots.txt"}
	for i := 0; i < 14; i++ {
		p := paths[0]
		if i > 0 {
			p = paths[i%len(paths)]
		}
		_, err = fmt.Fprintf(u, "GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nAccept: text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8\r\nAccept-Language: ru-RU,ru;q=0.9,en;q=0.8\r\nAccept-Encoding: gzip\r\nConnection: keep-alive\r\n\r\n", p, host, ua)
		if err != nil {
			break
		}
		var resp *http.Response
		if resp, err = http.ReadResponse(br, nil); err != nil {
			break
		}
		var body bytes.Buffer
		_, err = io.Copy(&body, io.LimitReader(resp.Body, *want*2))
		r.Reqs++
		r.Raw = c.n.Load()
		if i == 0 {
			r.Code = resp.StatusCode
			if body.Len() < 150_000 {
				t := text(body.Bytes())
				r.Mark, r.Robot = mark(t), resp.StatusCode >= 400 && robot(resp.Header, t)
				if p := big.Find(t); p != nil && r.Robot {
					r.script = "/" + string(p)
				}
			}
			if l := resp.Header.Get("Location"); l != "" && resp.StatusCode/100 == 3 {
				next = l
			}
		}
		if err != nil || resp.Close || r.Raw >= *want {
			break
		}
	}
	r.Raw = c.n.Load()
	switch {
	case err == nil, r.Raw >= *want:
		r.State = "ok"
	case r.Reqs == 0 && r.Code == 0:
		r.State, r.Err = "http", why(err)
	case why(err) == "timeout":
		r.State, r.Err = "cut", "timeout"
	case r.Reqs > 0 && r.Code > 0 && (why(err) == "eof" || why(err) == "reset"):
		// сервер закрыл соединение между ответами: это не обрыв; а вот посреди тела обрыв
		r.State, r.Err = "ok", why(err)
	default:
		r.State, r.Err = "http", why(err)
	}
	return
}

func probe(d string) Result {
	r := Result{Domain: d}
	host, path := d, "/"
	if i := strings.IndexByte(d, '/'); i > 0 { // у доменов картинок главная пустая: можно дать полный путь
		host, path = d[:i], d[i:]
	}
	for hop := 0; hop < 4; hop++ {
		next := visit(host, path, &r)
		if hop == 0 && r.State == "dns" && !strings.HasPrefix(host, "www.") {
			host = "www." + host
			continue
		}
		if next == "" || r.State != "ok" || r.Mark != "" {
			break
		}
		b := &url.URL{Scheme: "https", Host: host, Path: path}
		n, err := b.Parse(next)
		if err != nil || n.Hostname() == "" || (n.Hostname() == host && n.RequestURI() == path) {
			break
		}
		if n.Hostname() == host && hop > 1 {
			break
		}
		host, path = n.Hostname(), n.RequestURI()
	}
	if r.State == "ok" && r.script != "" {
		// Страница-проверка маленькая, и сервер сразу закрывает соединение: обрыв на ней не виден. Берём её большой файл.
		first := r
		visit(host, r.script, &r)
		r.Code, r.Mark, r.Robot = first.Code, first.Mark, true
	}
	return r
}

func main() {
	flag.Parse()
	if *relay != "" {
		serve()
		return
	}
	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var list []string
	for s := bufio.NewScanner(f); s.Scan(); {
		if t := strings.TrimSpace(s.Text()); t != "" && t[0] != '#' {
			list = append(list, t)
		}
	}
	o, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w := bufio.NewWriter(o)
	jobs, res := make(chan string), make(chan Result, 256)
	var wg sync.WaitGroup
	for range *workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
				ch := make(chan Result, 1)
				go func() { ch <- probe(d) }()
				select {
				case r := <-ch:
					res <- r
				case <-ctx.Done():
					res <- Result{Domain: d, State: "http", Err: "долго"}
				}
				cancel()
			}
		}()
	}
	go func() {
		for _, d := range list {
			jobs <- d
		}
		close(jobs)
		wg.Wait()
		close(res)
	}()
	t0, n, cnt := time.Now(), 0, map[string]int{}
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	for r := range res {
		e.Encode(r)
		n++
		cnt[r.State]++
		if n%500 == 0 {
			fmt.Fprintf(os.Stderr, "%s %d/%d %v\n", time.Since(t0).Round(time.Second), n, len(list), cnt)
			w.Flush()
		}
	}
	w.Flush()
	o.Close()
	fmt.Fprintf(os.Stderr, "готово: %s, %d, %v\n", time.Since(t0).Round(time.Second), n, cnt)
}
