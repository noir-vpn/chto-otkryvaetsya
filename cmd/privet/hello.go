// Приветствия: TDLib (все ветки), варианты с правками, настоящие браузерные через utls.
package main

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"io"
	mrand "math/rand/v2"
	"net"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"
)

func rnd(n int) []byte { b := make([]byte, n); rand.Read(b); return b }
func x25519pub() []byte {
	k, _ := ecdh.X25519().GenerateKey(rand.Reader)
	return k.PublicKey().Bytes()
}
func mlkemPub() []byte    { k, _ := mlkem.GenerateKey768(); return k.EncapsulationKey().Bytes() }
func l16(b []byte) []byte { return append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...) }
func cat(p ...[]byte) []byte {
	var o []byte
	for _, x := range p {
		o = append(o, x...)
	}
	return o
}
func s(x string) []byte { return []byte(x) }

const (
	sigNew = "\x00\x0d\x00\x18\x00\x16\x09\x04\x09\x05\x09\x06\x04\x03\x08\x04\x04\x01\x05\x03\x08\x05\x05\x01\x08\x06\x06\x01" // TDLib с 15.08.2026: плюс три ML-DSA
	sigOld = "\x00\x0d\x00\x12\x00\x10\x04\x03\x08\x04\x04\x01\x05\x03\x08\x05\x05\x01\x08\x06\x06\x01"                         // до 15.08.2026
)

func greases() [][]byte {
	g := make([][]byte, 7)
	for i := range g {
		v := byte(mrand.IntN(16))<<4 | 0x0a
		g[i] = []byte{v, v}
	}
	if g[3][0] == g[2][0] {
		v := g[3][0] ^ 0x10
		g[3] = []byte{v, v}
	}
	return g
}

func sniExt(domain string) []byte {
	return cat(s("\x00\x00"), l16(l16(cat(s("\x00"), l16(s(domain))))))
}

// seal кладёт в поле random то же, что Telegram: HMAC-SHA256 от записи, в последних 4 байтах время.
func seal(body []byte, plainRandom bool) []byte {
	rec := cat(s("\x16\x03\x01"), l16(cat(s("\x01\x00"), l16(body))))
	m := hmac.New(sha256.New, rnd(16)) // секрет случайный: серверу всё равно, снаружи не отличить от настоящего
	m.Write(rec)
	h := m.Sum(nil)
	if plainRandom {
		h = rnd(32)
	} else {
		binary.LittleEndian.PutUint32(h[28:], binary.LittleEndian.Uint32(h[28:])^uint32(time.Now().Unix()))
	}
	copy(rec[11:43], h)
	return rec
}

// tdlib: ветка не-Darwin из td/mtproto/TlsInit.cpp (те же байты у Telegram Desktop). variant: td или td-правка[-правка].
func tdlib(domain, variant string) []byte {
	has := func(x string) bool { return strings.Contains(variant+"-", "-"+x+"-") }
	g := greases()
	echKey := x25519pub()
	if has("old") {
		echKey = rnd(32) // до 15.08.2026 вместо ключа стояли случайные байты
	}
	ech := cat(s("\xfe\x0d"), l16(cat(s("\x00\x00\x01\x00\x01"), rnd(1), s("\x00\x20"), echKey, l16(rnd(mrand.IntN(4)*32+144)))))
	sig := sigNew
	if has("old") || has("nomldsa") {
		sig = sigOld
	}
	groups := cat(s("\x00\x0a\x00\x0c\x00\x0a"), g[4], s("\x11\xec\x00\x1d\x00\x17\x00\x18"))
	share := cat(s("\x00\x33\x04\xef\x04\xed"), g[4], s("\x00\x01\x00\x11\xec\x04\xc0"), mlkemPub(), x25519pub(), s("\x00\x1d\x00\x20"), x25519pub())
	if has("x25519") {
		groups = cat(s("\x00\x0a\x00\x0a\x00\x08"), g[4], s("\x00\x1d\x00\x17\x00\x18"))
		share = cat(s("\x00\x33\x00\x2b\x00\x29"), g[4], s("\x00\x01\x00\x00\x1d\x00\x20"), x25519pub())
	}
	alpn := s("\x00\x10\x00\x0e\x00\x0c\x02\x68\x32\x08\x68\x74\x74\x70\x2f\x31\x2e\x31")
	if has("http11") {
		alpn = s("\x00\x10\x00\x0b\x00\x09\x08\x68\x74\x74\x70\x2f\x31\x2e\x31")
	}
	parts := [][]byte{
		sniExt(domain),
		s("\x00\x05\x00\x05\x01\x00\x00\x00\x00"),
		groups,
		s("\x00\x0b\x00\x02\x01\x00"),
		s(sig),
		alpn,
		s("\x00\x17\x00\x00"),
		s("\x00\x1b\x00\x03\x02\x00\x02"), s("\x00\x23\x00\x00"),
		cat(s("\x00\x2b\x00\x07\x06"), g[6], s("\x03\x04\x03\x03")),
		s("\x00\x2d\x00\x02\x01\x01"),
		share,
		s("\x44\xcd\x00\x05\x00\x03\x02\x68\x32"),
		ech,
		s("\xff\x01\x00\x01\x00"),
	}
	if !has("nosct") {
		parts = append(parts, s("\x00\x12\x00\x00"))
	}
	if has("etm") {
		parts = append(parts, s("\x00\x16\x00\x00"), s("\x00\x31\x00\x00"))
	}
	mrand.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
	exts := cat(g[2], s("\x00\x00"), cat(parts...), g[3], s("\x00\x01\x00"))
	if pad := 513 - (5 + 4 + 2 + 32 + 33 + 34 + 2 + 2 + len(exts)); pad > 0 { // Op::padding()
		exts = cat(exts, s("\x00\x15"), l16(make([]byte, pad)))
	}
	if has("psk") { // как в tdesktop PR #30910: последнее расширение, личность 32/105/256, подпись 32/48, всё случайное
		id := []int{32, 105, 256}[mrand.IntN(3)]
		bl := []int{32, 48}[mrand.IntN(2)]
		exts = cat(exts, s("\x00\x29"), l16(cat(l16(cat(l16(rnd(id)), rnd(4))), l16(cat([]byte{byte(bl)}, rnd(bl))))))
	}
	body := cat(s("\x03\x03"), make([]byte, 32), s("\x20"), rnd(32), s("\x00\x20"), g[0],
		s("\x13\x01\x13\x02\x13\x03\xc0\x2b\xc0\x2f\xc0\x2c\xc0\x30\xcc\xa9\xcc\xa8\xc0\x13\xc0\x14\x00\x9c\x00\x9d\x00\x2f\x00\x35\x01\x00"), l16(exts))
	return seal(body, has("rand"))
}

// darwin: ветка TD_DARWIN из того же файла (с 07.04.2026): порядок расширений постоянный, шифры и ALPN выбираются из двух наборов.
func darwin(domain string) []byte {
	g := greases()
	ciph := cat(s("\x00\x1c"), g[0], s("\x13\x02\x13\x01\x13\x03\xc0\x2c\xc0\x30\xc0\x2b\xcc\xa9\xc0\x2f\xcc\xa8\xc0\x0a\xc0\x09\xc0\x14\xc0\x13"))
	if mrand.IntN(2) == 1 {
		ciph = cat(s("\x00\x2a"), g[0], s("\x13\x02\x13\x03\x13\x01\xc0\x2c\xc0\x2b\xcc\xa9\xc0\x30\xc0\x2f\xcc\xa8\xc0\x0a\xc0\x09\xc0\x14\xc0\x13\x00\x9d\x00\x9c\x00\x35\x00\x2f\xc0\x08\xc0\x12\x00\x0a"))
	}
	alpn := s("\x00\x10\x00\x0b\x00\x09\x08\x68\x74\x74\x70\x2f\x31\x2e\x31")
	if mrand.IntN(2) == 1 {
		alpn = s("\x00\x10\x00\x0e\x00\x0c\x02\x68\x32\x08\x68\x74\x74\x70\x2f\x31\x2e\x31")
	}
	exts := cat(g[2], s("\x00\x00"), sniExt(domain),
		s("\x00\x17\x00\x00\xff\x01\x00\x01\x00\x00\x0a\x00\x0e\x00\x0c"), g[4],
		s("\x11\xec\x00\x1d\x00\x17\x00\x18\x00\x19\x00\x0b\x00\x02\x01\x00"), alpn,
		s("\x00\x05\x00\x05\x01\x00\x00\x00\x00\x00\x0d\x00\x16\x00\x14\x04\x03\x08\x04\x04\x01\x05\x03\x08\x05\x08\x05\x05\x01\x08\x06\x06\x01\x02\x01\x00\x12\x00\x00\x00\x33\x04\xef\x04\xed"),
		g[4], s("\x00\x01\x00\x11\xec\x04\xc0"), mlkemPub(), x25519pub(), s("\x00\x1d\x00\x20"), x25519pub(),
		s("\x00\x2d\x00\x02\x01\x01\x00\x2b\x00\x07\x06"), g[6], s("\x03\x04\x03\x03\x00\x1b\x00\x03\x02\x00\x01"), g[3], s("\x00\x01\x00"))
	return seal(cat(s("\x03\x03"), make([]byte, 32), s("\x20"), rnd(32), ciph, s("\x01\x00"), l16(exts)), false)
}

// smp собирает приветствие по параметрам SimpleX (Transport.hs: defaultSupportedParams): один ChaCha20, X448/X25519, Ed448/Ed25519, ALPN smp/1.
// Порядок расширений приблизительный: снимка настоящего клиента у нас нет.
func smp(domain, variant string) []byte {
	ext := func(t uint16, b []byte) []byte { return append(binary.BigEndian.AppendUint16(nil, t), l16(b)...) }
	ciph := s("\x13\x03\xcc\xa9")
	if variant == "smp-aes" {
		ciph = s("\x13\x01\x13\x02\x13\x03\xc0\x2b\xc0\x2f\xc0\x2c\xc0\x30\xcc\xa9\xcc\xa8")
	}
	groups, share := s("\x00\x1e\x00\x1d"), cat(s("\x00\x1e\x00\x38"), rnd(56))
	if variant == "smp-x25519" {
		groups, share = s("\x00\x1d\x00\x17"), cat(s("\x00\x1d\x00\x20"), x25519pub())
	}
	sig := s("\x08\x08\x08\x07")
	if variant == "smp-rsa" {
		sig = s("\x04\x03\x08\x04\x04\x01\x05\x03\x08\x05\x05\x01\x08\x06\x06\x01\x08\x08\x08\x07")
	}
	var e []byte
	if variant == "smp-sni" {
		e = append(e, ext(0, l16(cat(s("\x00"), l16(s(domain)))))...)
	}
	e = append(e, ext(0x17, nil)...)
	if variant != "smp-noalpn" {
		a := s("\x05smp/1")
		if variant == "smp-h2" {
			a = s("\x02h2\x08http/1.1")
		}
		e = append(e, ext(0x10, l16(a))...)
	}
	e = append(e, cat(ext(0x0a, l16(groups)), ext(0x0b, s("\x01\x00")), ext(0x0d, l16(sig)), ext(0x2b, s("\x04\x03\x04\x03\x03")), ext(0x2d, s("\x01\x01")), ext(0x33, l16(share)))...)
	body := cat(s("\x03\x03"), rnd(32), s("\x20"), rnd(32), l16(ciph), s("\x01\x00"), l16(e))
	return cat(s("\x16\x03\x01"), l16(cat(s("\x01\x00"), l16(body))))
}

type capConn struct {
	net.Conn
	buf []byte
}

func (c *capConn) Write(b []byte) (int, error) { c.buf = append(c.buf, b...); return len(b), nil }
func (c *capConn) Read(b []byte) (int, error)  { return 0, io.EOF }

var browsers = map[string]utls.ClientHelloID{
	"chrome155": utls.HelloChrome_155, "chrome133": utls.HelloChrome_133, "chrome131": utls.HelloChrome_131, "chrome120": utls.HelloChrome_120,
	"firefox148": utls.HelloFirefox_148, "firefox120": utls.HelloFirefox_120, "safari26": utls.HelloSafari_26_3, "safari16": utls.HelloSafari_16_0,
	"ios14": utls.HelloIOS_14, "go": utls.HelloGolang,
}

func viaUTLS(domain string, id utls.ClientHelloID) []byte {
	a, _ := net.Pipe()
	c := &capConn{Conn: a}
	utls.UClient(c, &utls.Config{ServerName: domain, InsecureSkipVerify: true}, id).Handshake()
	return c.buf
}

func build(variant, sni string) []byte {
	if id, ok := browsers[variant]; ok {
		return viaUTLS(sni, id)
	}
	switch {
	case variant == "td-darwin":
		return darwin(sni)
	case strings.HasPrefix(variant, "smp"):
		return smp(sni, variant)
	case variant == "td" || strings.HasPrefix(variant, "td-"):
		return tdlib(sni, variant)
	}
	return nil
}
