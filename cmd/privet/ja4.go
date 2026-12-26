package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

func isGrease(v uint16) bool { return v&0x0f0f == 0x0a0a && v>>8 == v&0xff }

// ja4 считает отпечаток по правилам FoxIO: https://github.com/FoxIO-LLC/ja4/blob/main/technical_details/JA4.md
func ja4(rec []byte) string {
	var hs []byte
	for len(rec) >= 5 && rec[0] == 0x16 {
		n := int(binary.BigEndian.Uint16(rec[3:]))
		if len(rec) < 5+n {
			break
		}
		hs = append(hs, rec[5:5+n]...)
		rec = rec[5+n:]
	}
	if len(hs) < 40 || hs[0] != 1 {
		return "?"
	}
	p := hs[4:]
	ver := binary.BigEndian.Uint16(p)
	p = p[34:]
	p = p[1+int(p[0]):]
	n := int(binary.BigEndian.Uint16(p))
	cs := p[2 : 2+n]
	p = p[2+n:]
	p = p[1+int(p[0]):]
	var ciph, exts, sigs []string
	for i := 0; i+1 < len(cs); i += 2 {
		if v := binary.BigEndian.Uint16(cs[i:]); !isGrease(v) {
			ciph = append(ciph, fmt.Sprintf("%04x", v))
		}
	}
	next, sni, alpn := 0, "i", "00"
	if len(p) > 2 {
		p = p[2:]
	}
	for len(p) >= 4 {
		t, l := binary.BigEndian.Uint16(p), int(binary.BigEndian.Uint16(p[2:]))
		b := p[4 : 4+l]
		p = p[4+l:]
		if isGrease(t) {
			continue
		}
		next++
		switch t {
		case 0:
			sni = "d"
			continue
		case 0x10:
			if l > 3 {
				a := string(b[3 : 3+int(b[2])])
				alpn = a[:1] + a[len(a)-1:]
			}
			continue
		case 0x2b:
			for i := 1; i+1 < len(b); i += 2 {
				if v := binary.BigEndian.Uint16(b[i:]); !isGrease(v) && v > ver {
					ver = v
				}
			}
		case 0x0d:
			for i := 2; i+1 < len(b); i += 2 {
				if v := binary.BigEndian.Uint16(b[i:]); !isGrease(v) {
					sigs = append(sigs, fmt.Sprintf("%04x", v))
				}
			}
		}
		exts = append(exts, fmt.Sprintf("%04x", t))
	}
	sort.Strings(ciph)
	sort.Strings(exts)
	h := func(x string) string {
		if x == "" {
			return "000000000000"
		}
		d := sha256.Sum256([]byte(x))
		return hex.EncodeToString(d[:])[:12]
	}
	c := strings.Join(exts, ",")
	if len(sigs) > 0 {
		c += "_" + strings.Join(sigs, ",")
	}
	v := map[uint16]string{0x0304: "13", 0x0303: "12", 0x0302: "11", 0x0301: "10"}[ver]
	return fmt.Sprintf("t%s%s%02d%02d%s_%s_%s", v, sni, min(len(ciph), 99), min(next, 99), alpn, h(strings.Join(ciph, ",")), h(c))
}
