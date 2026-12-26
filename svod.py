#!/usr/bin/env python3
"""svod: сравнивает прогон из России с прогоном из-за границы и раскладывает сайты по полкам.

    svod.py итог   --doma home1.jsonl home2.jsonl … --tam abroad1.jsonl … --data data/
    svod.py повтор --doma home1.jsonl --tam abroad1.jsonl > povtor.txt     какие сайты проверить ещё раз

Правило одно: сайт попадает в список, только если за границей он в тот же час открывался, а из России не открылся ни разу из всех попыток.
"""
import argparse, collections, datetime, json, os, re, sys

GEO_CODES = {403, 451}


def load(files):
    out = collections.defaultdict(list)
    for f in files:
        for l in open(f, encoding="utf-8"):
            r = json.loads(l)
            out[r["d"]].append(r)
    return out


def closed_itself(h, t):
    """Сайт сам не пускает Россию: отвечает отказом, а за границей отдаёт страницу. Проверка «я не робот» отказом не считается."""
    if h.get("code", 0) >= 400 and h.get("mark"):
        return True
    ok = [x for x in t if x["s"] == "ok" and 200 <= x.get("code", 0) < 400]
    return h.get("code") in GEO_CODES and not h.get("robot") and h["s"] in ("ok", "cut") and bool(ok)


def one(h, t):
    """h: попытки из России, t: из-за границы. Возвращает полку."""
    alive = [x for x in t if x["s"] == "ok"]
    if not alive:
        return "?"  # не открылся и там: сайт лежит или это не сайт
    if h and all(closed_itself(x, t) for x in h if x["s"] in ("ok", "cut")) and any(x["s"] in ("ok", "cut") for x in h):
        return "geo"
    bad = [x for x in h if x["s"] != "ok"]
    if not bad or len(bad) == 1 and len(h) > 2:
        return "ok"  # одна осечка из трёх и больше: случайность
    if len(bad) < len(h):
        return "flaky"
    kinds = collections.Counter("cut" if x["s"] == "cut" else "dns" if x["s"] == "dns" else "block" for x in bad)
    return kinds.most_common(1)[0][0]


def suffix(d):
    d = d.split("/")[0]
    return d[4:] if d.startswith("www.") else d


def names(path):
    for l in open(path, encoding="utf-8"):
        if l.strip() and l[0] != "#":
            n, ds, sec, ru = l.rstrip("\n").split("\t")
            yield n, [x.strip() for x in ds.split(",")], sec, ru


# что считаем поломкой: чем раньше в списке, тем хуже
WORST = ["block", "dns", "cut", "geo", "flaky", "ok", "?"]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("cmd", choices=["итог", "повтор"])
    p.add_argument("--doma", nargs="+", required=True)
    p.add_argument("--tam", nargs="+", required=True)
    p.add_argument("--noir", nargs="*", default=[], help="прогоны через выходы Noir: какие сервисы там открываются")
    p.add_argument("--data", default="data")
    p.add_argument("--imena", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), "vhod/imena.tsv"))
    a = p.parse_args()
    H, T = load(a.doma), load(a.tam)
    if a.cmd == "повтор":
        for d, h in H.items():
            if one(h, T.get(d, [])) not in ("ok", "?"):
                print(d)
        return
    shelf = {d: one(h, T.get(d, [])) for d, h in H.items()}
    known = {suffix(d) for _, ds, _, _ in names(a.imena) for d in ds}
    path = os.path.join(os.path.dirname(a.imena), "obschie.txt")
    shared = {l.strip() for l in open(path, encoding="utf-8") if l[0] != "#"} - known  # домен хостинга целиком в обход не пускаем
    os.makedirs(a.data, exist_ok=True)
    os.makedirs("spiski", exist_ok=True)
    day = datetime.date.today().isoformat()
    lists = {}
    for k in ("block", "cut", "geo"):
        ks = {"block", "dns"} if k == "block" else {k}
        lists[k] = sorted({suffix(d) for d, s in shelf.items() if s in ks} - shared)
    # имя целиком накрывает свои поддомены: a.b.com не нужен, если есть b.com
    lists["all"] = sorted(set().union(*lists.values()))
    for k, v in lists.items():
        full = set(v)
        lists[k] = [d for d in v if not any(".".join(d.split(".")[i:]) in full for i in range(1, d.count(".")))]
    for k, v in lists.items():
        write_lists(k, v, day)
    write_dat(lists)
    svc = []
    for n, ds, sec, ru in names(a.imena):
        parts = [{"d": d.split("/")[0], "s": shelf.get(d, "?"), "kb": round(max((x.get("raw", 0) for x in H.get(d, [])), default=0) / 1024)} for d in ds]
        known = [x["s"] for x in parts if x["s"] != "?"]
        main_, rest = parts[0]["s"], [x["s"] for x in parts[1:] if x["s"] != "?"]
        if main_ == "?" and known:
            main_ = known[0]
        state = main_
        if main_ == "ok" and any(s in ("block", "cut", "dns") for s in rest):
            state = "half"  # сам сайт открывается, но его картинки или файлы нет
        if main_ == "cut" and "block" in rest:
            state = "block"  # сайт ещё начинает грузиться, а сама служба закрыта: так у Signal
        svc.append({"n": n, "ru": ru, "sec": sec, "s": state, "parts": parts})
    if a.noir:
        N = load(a.noir)
        good = lambda d: any(x["s"] == "ok" and not closed_itself(x, T.get(d, [])) for x in N.get(d, []))
        ok = [n for n, ds, _, _ in names(a.imena) if all(good(d) for d in ds if shelf.get(d, "?") != "?") and good(ds[0])]
        json.dump({"day": day, "ok": ok}, open(f"{a.data}/cherez-noir.json", "w", encoding="utf-8"), ensure_ascii=False, indent=0)
    cnt = collections.Counter(shelf.values())
    json.dump({"day": day, "checked": len(shelf), "count": dict(cnt), "services": svc}, open(f"{a.data}/servisy.json", "w", encoding="utf-8"), ensure_ascii=False, indent=1)
    with open(f"{a.data}/vse.csv", "w", encoding="utf-8") as f:
        f.write("domain,state,kb,code\n")
        for d in sorted(shelf):
            h = H[d][-1]
            f.write(f"{d},{shelf[d]},{round(h.get('raw', 0) / 1024)},{h.get('code', '')}\n")
    hist = f"{a.data}/istoriya.csv"
    old = [l for l in open(hist, encoding="utf-8")] if os.path.exists(hist) else ["day,checked,ok,block,cut,geo,flaky\n"]
    old = [l for l in old if not l.startswith(day)]
    old.append(f"{day},{len(shelf) - cnt['?']},{cnt['ok']},{cnt['block'] + cnt['dns']},{cnt['cut']},{cnt['geo']},{cnt['flaky']}\n")
    open(hist, "w", encoding="utf-8").writelines(old)
    print(day, dict(cnt), {k: len(v) for k, v in lists.items()})


TITLE = {"block": "не открываются совсем", "cut": "обрываются на первых килобайтах", "geo": "сами закрыли Россию", "all": "всё вместе"}


def write_lists(k, v, day):
    head = f"# {TITLE[k]}. Проверено {day} с домашней линии в России. https://github.com/noir-vpn/chto-otkryvaetsya\n"
    open(f"spiski/{k}.lst", "w").write("\n".join(v) + "\n")  # без шапки: podkop и dnsmasq берут файл как есть
    json.dump({"version": 2, "rules": [{"domain_suffix": v}]}, open(f"spiski/{k}-singbox.json", "w"), indent=0)
    open(f"spiski/{k}-mihomo.yaml", "w").write(head + "payload:\n" + "".join(f"  - '+.{d}'\n" for d in v))
    open(f"spiski/{k}-dnsmasq.conf", "w").write(head + "".join(f"nftset=/{d}/4#inet#fw4#vpn_domains\n" for d in v))


def write_dat(lists):
    """geosite.dat для Xray: ext:noir.dat:cut. Формат protobuf собираем руками, он из трёх полей."""
    def vint(n):
        b = b""
        while True:
            c = n & 127
            n >>= 7
            if n:
                b += bytes([c | 128])
            else:
                return b + bytes([c])

    def field(num, data):
        return vint(num << 3 | 2) + vint(len(data)) + data

    out = b""
    for k, v in lists.items():
        body = field(1, k.upper().encode())
        for d in v:
            body += field(2, b"\x08\x02" + field(2, d.encode()))  # type=2: домен вместе с поддоменами
        out += field(1, body)
    open("spiski/noir.dat", "wb").write(out)


if __name__ == "__main__":
    main()
