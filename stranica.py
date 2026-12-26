#!/usr/bin/env python3
"""stranica: из data/servisy.json и data/vse.csv делает сайт (папка docs/) и таблицу в README."""
import csv, html, json, os, re, shutil

SITE = "https://noir-vpn.github.io/chto-otkryvaetsya/"
REPO = "https://github.com/noir-vpn/chto-otkryvaetsya"
PULS = "https://raw.githubusercontent.com/noir-vpn/puls/main/wikipedia.json"
BOT = "https://t.me/NoirVPN_bot?start=otkryvaetsya"
NOIR = "https://noirvpn.pro/?utm_source=otkryvaetsya"
MONTHS = "января февраля марта апреля мая июня июля августа сентября октября ноября декабря".split()

LABEL = {"ok": "открывается", "half": "наполовину", "cut": "обрывается", "block": "не открывается", "dns": "не открывается", "geo": "закрыл Россию сам", "flaky": "через раз", "?": "не проверено"}
MARK = {"ok": "✅", "half": "🟡", "cut": "🟡", "block": "⛔", "dns": "⛔", "geo": "🌍", "flaky": "🟡", "?": "·"}
CLS = {"ok": "ok", "half": "mid", "cut": "mid", "flaky": "mid", "block": "bad", "dns": "bad", "geo": "geo", "?": "none"}

PART = {
    "ok": "открылся целиком",
    "cut": "дошло {kb} КБ, дальше тишина",
    "block": "соединиться не удалось ни разу",
    "dns": "для России не выдаётся адрес",
    "geo": "ответил отказом: Россия закрыта",
    "flaky": "то открывался, то нет",
    "?": "не проверен",
}

WHY = {
    "block": "Соединение не проходит: компьютер стучится, ответа нет. За границей этот же адрес в тот же час открылся. Обычно это блокировка у провайдера, реже сам сервис закрылся от российских адресов. С вашим компьютером, браузером и роутером всё в порядке.",
    "dns": "Когда адрес спрашивают из России, его не выдают. За границей этот же сайт в тот же час открылся.",
    "cut": "Соединение начинается нормально, а после первых 10–30 килобайт замолкает. Поэтому страница висит, приходит без картинок или без стилей. Так провайдеры обходятся с целыми зарубежными дата-центрами, и сайты попадают под это вместе с соседями. Сам сайт работает.",
    "half": "Сама страница открывается, а её картинки или файлы лежат на другом адресе, и он из России не отдаётся. Отсюда серые пятна вместо картинок и вечная загрузка.",
    "geo": "Это решение самого сервиса: он видит российский адрес и отвечает отказом. Провайдер ни при чём.",
    "flaky": "В одних попытках сайт открылся, в других завис. Обычно это значит, что у сайта несколько адресов и часть из них провайдер не пропускает.",
    "ok": "Из домашней сети сайт открылся и отдал страницу целиком. Если у вас не открывается, дело в вашей сети, программе или в самом сервисе, а на мобильном интернете ещё и в белых списках.",
    "?": "Сегодня проверить не получилось.",
}

HELP = {
    "block": "Смена DNS не поможет: не проходит само соединение. Помогает VPN или правило на роутере, которое пускает этот сайт в обход.",
    "cut": "Смена DNS и перезагрузка не помогут. Помогает VPN или правило на роутере, которое пускает этот сайт в обход.",
    "dns": "Помогает VPN: адрес тогда спрашивают уже не из России.",
    "half": "Помогает VPN или правило на роутере для адресов с картинками из таблицы выше.",
    "geo": "Сайт откроется с зарубежного адреса. У сервиса при этом свои правила насчёт России, прочитайте их, прежде чем платить или хранить там важное.",
    "flaky": "Обновите страницу пару раз. Надолго помогает только VPN.",
    "ok": "Проверьте с другой сети: если с Wi‑Fi открывается, а с мобильного нет, у оператора включены белые списки.",
    "?": "",
}

META = "Instagram и Facebook принадлежат компании Meta, её деятельность в России признана экстремистской и запрещена."

CSS = """
@font-face{font-family:Geist;src:url(ROOTgeist.woff2) format("woff2");font-weight:100 900;font-display:swap}
:root{--bg:#0B0B0C;--fg:#F4F4F5;--dim:#A0A0A6;--line:#232327;--card:#141417;--red:#E11D2E;--ok:#4ADE80;--mid:#FBBF24;--bad:#F87171;--geo:#93C5FD}
*{box-sizing:border-box}html{color-scheme:dark}
body{margin:0;background:var(--bg);color:var(--fg);font:17px/1.55 Geist,-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased}
main,header,footer{max-width:760px;margin:0 auto;padding:0 20px}
header{display:flex;justify-content:space-between;align-items:center;padding-top:22px;font-size:15px}
a{color:inherit;text-decoration:underline;text-decoration-color:#52525B;text-underline-offset:3px}a:hover{text-decoration-color:var(--fg)}
header a{text-decoration:none;color:var(--dim)}header a.logo{color:var(--fg);font-weight:600;font-size:19px;letter-spacing:-.02em}header .logo i{color:var(--red);font-style:normal}
h1{font-size:clamp(32px,6.4vw,48px);line-height:1.08;letter-spacing:-.03em;font-weight:600;margin:56px 0 16px;text-wrap:balance}
h2{font-size:23px;line-height:1.25;letter-spacing:-.015em;font-weight:600;margin:56px 0 12px}h3{font-size:15px;color:var(--dim);font-weight:500;margin:32px 0 4px}
p{margin:0 0 14px;max-width:62ch}.dim{color:var(--dim)}
input{width:100%;padding:17px 18px;margin:10px 0 0;border:1px solid #3F3F46;border-radius:14px;background:var(--card);color:var(--fg);font:inherit;font-size:19px;outline:none}
input:focus-visible{border-color:var(--fg)}input::placeholder{color:#71717A}
label{display:block;margin-top:28px;color:var(--dim);font-size:15px}
#out{min-height:72px;padding:16px 2px 0;font-size:19px}#out small{display:block;color:var(--dim);font-size:15px;margin-top:3px}
.bar{display:flex;gap:3px;height:10px;margin:30px 0 0}.bar i{border-radius:3px;min-width:4px}
.num{display:grid;grid-template-columns:repeat(4,1fr);gap:18px 20px;margin:16px 0 0}
.num b{display:block;font-size:27px;line-height:1.15;font-weight:600;letter-spacing:-.02em;font-variant-numeric:tabular-nums}.num span{color:var(--dim);font-size:14px;line-height:1.35;display:block;margin-top:2px}
.card{display:block;margin:34px 0 0;padding:18px 20px;border:1px solid var(--line);border-radius:16px;background:var(--card);text-decoration:none}.card b{font-weight:600;display:block}.card span{color:var(--dim);font-size:15px}a.card:hover{border-color:#52525B}
ul.t{list-style:none;margin:0;padding:0}ul.t li{display:flex;justify-content:space-between;gap:16px;padding:9px 0;border-bottom:1px solid var(--line)}ul.t a,.rest a{text-decoration:none}ul.t a:hover,.rest a:hover{text-decoration:underline}
.rest{padding:10px 0 0;font-size:15px;color:var(--dim);max-width:none;margin:0}.rest a{color:var(--fg)}
.s{white-space:nowrap;font-size:15px}.s.ok{color:var(--ok)}.s.mid{color:var(--mid)}.s.bad{color:var(--bad)}.s.geo{color:var(--geo)}.s.none{color:#71717A}
table{width:100%;border-collapse:collapse;font-size:15px}td,th{text-align:left;padding:11px 14px 11px 0;border-bottom:1px solid var(--line);vertical-align:top}th{color:var(--dim);font-weight:500}td:first-child{overflow-wrap:anywhere}td .s{white-space:normal}
code{font:14px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;background:var(--card);padding:2px 6px;border-radius:6px;word-break:break-all}
.big{font-size:20px;margin:0}.cta{display:inline-block;margin:8px 0 0;padding:14px 22px;border-radius:14px;background:var(--fg);color:var(--bg);text-decoration:none;font-weight:600}.cta:hover{background:#fff}
footer{margin-top:80px;padding-top:22px;padding-bottom:44px;border-top:1px solid var(--line);color:var(--dim);font-size:14px}footer p{margin:0 0 8px}
@media(max-width:560px){body{font-size:16px}h1{margin-top:42px}.num{grid-template-columns:1fr 1fr}h2{margin-top:46px}}
"""

WIKI_CSS = """
.now{display:flex;align-items:center;gap:12px;font-size:21px;margin:6px 0 0}.now i{width:12px;height:12px;border-radius:50%;background:#52525B;flex:none}.now.ok i{background:var(--ok)}.now.bad i{background:var(--bad)}
.day{margin:14px 0 0}.day div{display:flex;justify-content:space-between;font-size:14px;color:var(--dim);margin-bottom:6px}.day svg{display:block;width:100%;height:34px;border-radius:6px;background:var(--card)}
.hours{display:flex;justify-content:space-between;color:#71717A;font-size:13px;margin-top:6px;font-variant-numeric:tabular-nums}
"""


def e(s):
    return html.escape(str(s), quote=True)


def slug(n):
    return re.sub(r"[^a-z0-9]+", "-", {"Фикбук": "ficbook"}.get(n, n).lower()).strip("-")


def page(path, title, desc, body, root, extra="", css="", foot=""):
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    sub = os.path.relpath(os.path.dirname(path), "docs")
    url = SITE + ("" if sub == "." else sub + "/")
    open(path, "w", encoding="utf-8").write(f"""<!DOCTYPE html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{e(title)}</title><meta name="description" content="{e(desc)}"><link rel="canonical" href="{url}">
<meta property="og:type" content="website"><meta property="og:title" content="{e(title)}"><meta property="og:description" content="{e(desc)}"><meta property="og:url" content="{url}"><meta property="og:locale" content="ru_RU">
<meta name="theme-color" content="#0B0B0C"><link rel="icon" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='8' fill='%230B0B0C'/%3E%3Ccircle cx='16' cy='16' r='6' fill='%23E11D2E'/%3E%3C/svg%3E">
<style>{CSS.replace('ROOT', root)}{css}</style>{extra}</head><body>
<header><a class="logo" href="{NOIR}">noir<i>.</i></a><a href="{root}">{'Все сайты' if root != './' else ''}</a></header>
<main>{body}</main>
<footer><p>Проверяет <a href="{NOIR}">Noir</a>, VPN для России: измеритель стоит в обычной домашней сети. <a href="{REPO}">Код, данные и списки для роутеров</a> открыты.</p>{f'<p>{foot}</p>' if foot else ''}</footer>
</body></html>
""")
    return url


def fmt(v):
    return f"{v:,}".replace(",", " ")


def trial(day, n):
    return f"<h2>Через Noir {e(n)} открывается</h2><p>Проверили {day} тем же способом. Noir это наш VPN: ставится за пару минут, первые 7 дней бесплатно, карта не нужна.</p><a class='cta' href='{BOT}'>Попробовать 7 дней</a><p class='dim' style='margin-top:14px'>Telegram не открывается? <a href='{NOIR}'>Зайдите через сайт</a>.</p>"


def main():
    d = json.load(open("data/servisy.json", encoding="utf-8"))
    y, m, dd = map(int, d["day"].split("-"))
    day = f"{dd} {MONTHS[m - 1]}"
    c = d["count"]
    noir = json.load(open("data/cherez-noir.json", encoding="utf-8")) if os.path.exists("data/cherez-noir.json") else {"day": d["day"], "ok": []}
    nd = f"{int(noir['day'][8:])} {MONTHS[int(noir['day'][5:7]) - 1]}"
    svc = sorted(d["services"], key=lambda s: s["n"].lower())
    for s in svc:
        if s["n"] == "Wikipedia":
            s["s"] = "flaky"  # её режут по расписанию, за одну ночь этого не увидеть: своя страница с поминутным рядом
    shutil.rmtree("docs", ignore_errors=True)
    os.makedirs("docs")
    shutil.copy("oformlenie/geist.woff2", "docs/geist.woff2")
    urls = []

    # страница каждого сервиса
    for s in svc:
        st, n = s["s"], s["n"]
        if n == "Wikipedia":
            continue
        head = {"ok": f"{n} открывается в России", "half": f"{n} в России открывается наполовину", "cut": f"{n} в России не догружается", "geo": f"{n} не пускает из России", "flaky": f"{n} в России открывается через раз", "?": n}.get(st, f"{n} не открывается в России")
        rows = "".join(f"<tr><td>{e(p['d'])}</td><td><span class='s {CLS[p['s']]}'>{e(PART[p['s']].format(kb=p['kb']))}</span></td></tr>" for p in s["parts"])
        cta = trial(nd, n) if st not in ("ok", "?") and n in noir["ok"] else ""
        body = f"""<h1>{e(head)}</h1><p class="big">Проверено {day} {y} года с домашнего интернета в России.</p>
<h2>Что увидели</h2><table><tr><th>Адрес</th><th>Что вышло</th></tr>{rows}</table>
<h2>Почему так</h2><p>{WHY[st]}</p>
<h2>Что делать</h2><p>{HELP[st]}</p>{cta}"""
        desc = f"{head}: проверка {day} {y} года с домашнего интернета. {WHY[st].split('.')[0]}."
        ld = {"@context": "https://schema.org", "@type": "FAQPage", "mainEntity": [{"@type": "Question", "name": f"{n} работает в России?", "acceptedAnswer": {"@type": "Answer", "text": f"{head} ({day} {y}). {WHY[st]} {HELP[st]}"}}]}
        u = page(f"docs/{slug(n)}/index.html", f"{head}: проверка {day}", desc, body, "../", f'<script type="application/ld+json">{json.dumps(ld, ensure_ascii=False)}</script>', foot=META if n in ("Instagram", "Facebook") else "")
        if st != "?":
            urls.append(u)
    urls += [wikipedia(noir, nd), five()]

    # главная
    secs = {}
    for s in svc:
        if s["s"] != "?":
            secs.setdefault(s["sec"], []).append(s)
    first = "Общение,Видео,Соцсети,ИИ,Игры,Музыка,Чтение,Работа,Дизайн,Учёба,Разработка".split(",")
    order = sorted(secs, key=lambda k: (first.index(k) if k in first else 99, k == "Прочее", -sum(x["s"] != "ok" for x in secs[k]), k))
    rank = {"block": 0, "dns": 0, "cut": 1, "half": 2, "flaky": 3, "geo": 4}
    tab = ""
    for k in order:
        bad = sorted((x for x in secs[k] if x["s"] != "ok"), key=lambda x: (rank[x["s"]], x["n"].lower()))
        good = [x for x in secs[k] if x["s"] == "ok"]
        tab += f"<h3>{e(k)}</h3>"
        if bad:
            tab += "<ul class='t'>" + "".join(f"<li><a href='{slug(x['n'])}/'>{e(x['n'])}</a><span class='s {CLS[x['s']]}'>{LABEL[x['s']]}</span></li>" for x in bad) + "</ul>"
        if good:
            tab += "<p class='rest'>Открываются: " + ", ".join(f"<a href='{slug(x['n'])}/'>{e(x['n'])}</a>" for x in good) + "</p>"
    total = d["checked"] - c.get("?", 0)
    parts = [("не открываются совсем", c.get("block", 0) + c.get("dns", 0), "bad"), ("обрываются на первых килобайтах", c.get("cut", 0) + c.get("flaky", 0), "mid"), ("сами закрыли Россию", c.get("geo", 0), "geo"), ("открываются", c.get("ok", 0), "ok")]
    bar = "".join(f"<i style='flex:{v};background:var(--{k})'></i>" for _, v, k in parts)
    nums = "".join(f"<div><b>{fmt(v)}</b><span>{t}</span></div>" for t, v, _ in parts)
    body = f"""<h1>Открывается ли сайт в России</h1>
<p>Каждую ночь открываем {fmt(total)} зарубежных сайтов с обычного домашнего интернета в России и в тот же час из-за границы. Последняя проверка: {day}.</p>
<label for="q">Название или адрес</label>
<input id="q" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="chess.com, дискорд, scryfall"><div id="out" aria-live="polite"></div>
<div class="bar" aria-hidden="true">{bar}</div><div class="num">{nums}</div>
<a class="card" href="wikipedia/"><b>Википедия пропадает примерно раз в два часа</b><span>Открываем её каждые 20 секунд. Посмотреть, что сейчас</span></a>
<a class="card" style="margin-top:12px" href="pyat-minut/"><b>VPN отваливается на пять минут и оживает сам</b><span>Нашли причину и что поменять в приложении</span></a>
<h2>Известные сайты</h2>{tab}
<h2>Почему сайт висит, хотя «не заблокирован»</h2><p>{WHY['cut']}</p><p>В реестре блокировок таких сайтов нет, поэтому проверка по реестру скажет, что всё хорошо.</p>
<h2>Списки для роутера</h2><p>Всё, что не открылось, собрано в готовые списки для podkop, Xray, sing-box, Mihomo и dnsmasq. <a href="{REPO}#списки">Забрать на GitHub</a></p>
<h2>Как проверяем</h2><p>Измеритель стоит в домашней сети в центральной России и открывает сайт как браузер. Если не вышло, пробует ещё дважды. В список сайт попадает, только если не открылся ни разу, а из-за границы в тот же час открылся. У другого провайдера может быть иначе, на мобильном интернете точно иначе.</p>
<p>Казино, порно, пиратские сайты и политику не проверяем.</p>
<h2>Если нужно, чтобы открывалось</h2><p>Мы делаем Noir, VPN для России. Ставится за пару минут, первые 7 дней бесплатно, карта не нужна.</p><a class="cta" href="{BOT}">Попробовать 7 дней</a><p class="dim" style="margin-top:14px">Telegram не открывается? <a href="{NOIR}">Зайдите через сайт</a>.</p>
<script>
const S={json.dumps([[s['n'], s['ru'], s['s'], slug(s['n']), [p['d'] for p in s['parts']]] for s in svc if s['s'] != '?'], ensure_ascii=False, separators=(',', ':'))};
const L={json.dumps(LABEL, ensure_ascii=False)},C={json.dumps(CLS)};let A=null,w=null;const q=document.getElementById('q'),o=document.getElementById('out');
const load=()=>w||(w=fetch('sajty.json').then(r=>r.json()).then(j=>{{A=j;show()}}));
const put=(n,s,h,x)=>{{o.replaceChildren();const a=document.createElement(h?'a':'span');a.textContent=n;if(h)a.href=h;const b=document.createElement('span');b.className='s '+C[s];b.style.fontSize='inherit';b.textContent=' '+L[s];o.append(a,b);if(x){{const m=document.createElement('small');m.textContent=x;o.append(m)}}}};
const T={{cut:'Начинает грузиться и замолкает на первых килобайтах. Сам сайт работает.',block:'Соединение не проходит. За границей в тот же час открылся.',dns:'Из России не выдаётся адрес.',geo:'Отказ пришёл от самого сайта.',flaky:'В одних попытках открылся, в других завис.',ok:'Открылся целиком с домашнего интернета.',half:'Сам сайт открывается, картинки или файлы нет.'}};
function show(){{let v=q.value.trim().toLowerCase().replace(/^https?:\\/\\//,'').replace(/\\/.*$/,'').replace(/^www\\./,'');if(v.length<2){{o.replaceChildren();return}}
const m=S.find(s=>s[0].toLowerCase()===v||s[1]===v||s[4].some(d=>d.replace(/^www\\./,'')===v))||S.find(s=>s[4].some(d=>d.endsWith('.'+v)))||S.find(s=>s[0].toLowerCase().startsWith(v)||s[1].startsWith(v));if(m)return put(m[0],m[2],m[3]+'/',m[3]==='wikipedia'?'Пропадает примерно раз в два часа. Что сейчас, видно на её странице.':T[m[2]]);
if(!A){{o.textContent='Ищу…';return load()}}let p=v;while(p.includes('.')){{for(const k in A)if(A[k].includes(p))return put(p,k,null,T[k]);p=p.slice(p.indexOf('.')+1)}}
o.textContent=v.includes('.')?'Этот сайт ещё не проверяли. Попросите добавить на GitHub.':''}}
q.addEventListener('focus',load,{{once:true}});q.addEventListener('input',show);
</script>"""
    urls.insert(0, page("docs/index.html", f"Открывается ли сайт в России: проверка {day} {y}", f"{fmt(total)} сайтов, проверенных {day} с домашнего интернета в России: что не открывается, что обрывается на первых килобайтах, а кто закрыл Россию сам.", body, "./", foot=META))

    by = {}
    for r in csv.DictReader(open("data/vse.csv", encoding="utf-8")):
        if r["state"] != "?" and "/" not in r["domain"]:
            by.setdefault(r["state"], []).append(re.sub(r"^www\.", "", r["domain"]))
    json.dump(by, open("docs/sajty.json", "w", encoding="utf-8"), separators=(",", ":"))
    open("docs/sitemap.xml", "w").write('<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n' + "".join(f"<url><loc>{u}</loc><lastmod>{d['day']}</lastmod></url>\n" for u in urls) + "</urlset>\n")
    open("docs/robots.txt", "w").write(f"User-agent: *\nAllow: /\nSitemap: {SITE}sitemap.xml\n")
    open("docs/.nojekyll", "w").write("")

    # README: таблица и числа между метками
    if os.path.exists("README.md"):
        t = [f"Проверено **{day} {y}**: {fmt(total)} зарубежных сайтов. Открываются {fmt(c.get('ok', 0))}, не открываются {fmt(c.get('block', 0) + c.get('dns', 0))}, обрываются {fmt(c.get('cut', 0))}, сами закрыли Россию {fmt(c.get('geo', 0))}, через раз {fmt(c.get('flaky', 0))}.\n"]
        for k in order:
            bad = sorted((s for s in secs[k] if s["s"] != "ok"), key=lambda x: (rank[x["s"]], x["n"].lower()))
            good = [s for s in secs[k] if s["s"] == "ok"]
            t.append(f"**{k}.** " + ", ".join(f"{MARK[s['s']]} [{s['n']}]({SITE}{slug(s['n'])}/)" for s in bad + good) + "  ")
        rd = open("README.md", encoding="utf-8").read()
        rd = re.sub(r"(<!-- tablica -->\n)[\s\S]*?(<!-- /tablica -->)", lambda x: x.group(1) + "\n".join(t) + "\n" + x.group(2), rd)
        open("README.md", "w", encoding="utf-8").write(rd)
    print("страниц:", len(urls), "| разделов:", len(order))


def five():
    """Разовый замер 26.12.2026: приветствие и пять минут тишины. Повторить: cmd/privet."""
    rows = lambda t: "".join(f"<tr><td>{a}</td><td><span class='s {k}'>{b}</span></td></tr>" for a, b, k in t)
    who = rows([("Xray 2026 года до версии 26.11.9 и приложения на нём, отпечаток chrome", "пять ответов, потом тишина", "bad"), ("Xray 26.11.9 (9 ноября 2026) и новее, отпечаток chrome", "проходит", "ok"), ("Отпечаток firefox, старый и новый Xray", "проходит", "ok"), ("Отпечаток safari", "пять ответов, потом тишина", "bad"), ("Прокси Telegram с маскировкой под сайт (FakeTLS)", "пять ответов, потом тишина", "bad")])
    pace = rows([("подряд или раз в секунду", "3 ответа, потом тишина", "bad"), ("раз в 2 секунды", "4 ответа, потом тишина", "bad"), ("раз в 4 секунды", "5 ответов, потом тишина", "bad"), ("раз в 6 секунд и реже", "тишины не было", "ok")])
    nets = rows([("OVH", "25 адресов из 26", "bad"), ("Hetzner", "21 из 24", "bad"), ("Vultr", "11 из 11", "bad"), ("GTHost", "8 из 8", "bad"), ("Scaleway", "0 из 5", "ok")])
    body = f"""<h1>VPN отваливается на пять минут и оживает сам</h1>
<p class="big">Часто дело не в сервере и не в вашем интернете, а в том, как приложение здоровается с сервером. Мы это измерили 26 декабря 2026 года.</p>
<h2>Что происходит</h2><p>Фильтр у провайдера смотрит на первое сообщение соединения. Если оно похоже на Chrome 133, Safari 26 или Telegram, а таких соединений к одному адресу несколько подряд, адрес замолкает на пять минут. Соединение ещё устанавливается, но ответа нет ни на что. Потом всё снова работает, пока счётчик не наберётся заново.</p>
<p>VPN обычно открывает десятки соединений в минуту, поэтому может попадать под это снова и снова.</p>
<h2>Кого задевает</h2><table><tr><th>Что стоит</th><th>Что вышло</th></tr>{who}</table>
<h2>Что делать</h2><p><b>Обновите приложение.</b> Ядро Xray с версии 26.11.9 здоровается как свежий Chrome и проходит.</p>
<p><b>Обновления нет?</b> Откройте настройки сервера и поменяйте отпечаток (fingerprint, uTLS) с chrome или safari на firefox. В ссылке vless это часть <code>fp=chrome</code>, должно стать <code>fp=firefox</code>.</p>
<p><b>Отпечаток уже firefox, а всё равно отваливается?</b> Значит, причина другая, и эта страница не поможет.</p>
<h2>Сколько соединений проходит</h2><table><tr><th>Как часто</th><th>Что вышло</th></tr>{pace}</table>
<h2>Где это включено</h2><p>Зависит от сети, где стоит сервер, а не от страны.</p><table><tr><th>Хостер</th><th>Сколько адресов замолчало</th></tr>{nets}</table>
<h2>Как проверяли</h2><p>Обычный домашний интернет в центральной России (Ростелеком), больше 180 публичных серверов у разных хостеров, больше 2 300 соединений. Из-за границы в те же минуты 555 ответов из 555. «Проходит» засчитано, только если сразу после этого на том же адресе старое приветствие замолчало. Отдельно проверили настоящий Xray 26.9.9 и 26.12.22. Telegram проверяли имитацией его приветствия, а не самим приложением.</p>
<p>Это один провайдер и одна ночь. На мобильном интернете пока не проверяли. Повторить можно нашей программой <a href="{REPO}/tree/main/cmd/privet">privet</a>.</p>
<h2>В Noir это учтено</h2><p>Мы делаем VPN для России, и наши серверы здороваются как Firefox. Первые 7 дней бесплатно, карта не нужна.</p><a class="cta" href="{BOT}">Попробовать 7 дней</a><p class="dim" style="margin-top:14px">Telegram не открывается? <a href="{NOIR}">Зайдите через сайт</a>.</p>"""
    ld = {"@context": "https://schema.org", "@type": "FAQPage", "mainEntity": [{"@type": "Question", "name": "Почему VPN отваливается на пять минут и потом сам работает?", "acceptedAnswer": {"@type": "Answer", "text": "Фильтр провайдера узнаёт приветствие старого Chrome 133, Safari 26 или Telegram и после нескольких соединений подряд глушит адрес сервера на пять минут. Помогает обновить приложение (ядро Xray 26.11.9 и новее) или поставить отпечаток firefox вместо chrome."}}]}
    return page("docs/pyat-minut/index.html", "VPN отваливается на пять минут и оживает сам: причина и что делать", "Провайдер глушит адрес сервера на пять минут, если приложение здоровается как старый Chrome. Замер 26 декабря 2026 с домашнего интернета и что поменять в настройках.", body, "../", f'<script type="application/ld+json">{json.dumps(ld, ensure_ascii=False)}</script>')


def wikipedia(noir, nd):
    """Живая страница: ряд лежит в отдельном репозитории и обновляется сам, страницу для этого пересобирать не нужно."""
    body = f"""<h1>Википедия пропадает в России примерно раз в два часа</h1>
<div class="now" id="now"><i></i><span>Смотрю, что сейчас…</span></div><p class="dim" id="next" style="margin-top:8px"></p>
<h2>По дням</h2><p class="dim" id="hint">Красное: не открывалась. Время московское.</p><div id="days"></div>
<h2>Что происходит</h2><p>По замерам независимых исследователей, с 11 декабря 2026 года Википедия у части провайдеров перестаёт открываться примерно каждые два часа, на 10–15 минут, а потом возвращается сама. У нас это выглядит так же: соединение с сервером проходит, а ответа на первое же приветствие нет. Официально её не блокировали.</p>
<p>Мы открываем её каждые 20 секунд с домашнего интернета в центральной России (Ростелеком) и рядом открываем обычный сайт, чтобы не спутать с обрывом самой линии. У другого провайдера часы могут сдвигаться.</p>
<h2>Что делать</h2><p>Подождать: через четверть часа вернётся. Сменить DNS или браузер не поможет. Если статья нужна прямо сейчас, она откроется через VPN.</p>
{trial(nd, 'Википедия') if 'Wikipedia' in noir['ok'] else ''}
<h2>Данные</h2><p>Каждая попытка с 26 декабря лежит в открытом виде: <a href="https://github.com/noir-vpn/puls">github.com/noir-vpn/puls</a>. Берите для статей и исследований, ссылка на источник приветствуется.</p>
<script>
const $=i=>document.getElementById(i),hm=t=>new Date(t*1e3).toLocaleTimeString('ru-RU',{{hour:'2-digit',minute:'2-digit',timeZone:'Europe/Moscow'}}),M=60;
const dur=s=>{{const m=Math.max(1,Math.round(s/M));return m+' '+(m%10==1&&m%100!=11?'минуту':m%10>1&&m%10<5&&(m%100<10||m%100>20)?'минуты':'минут')}};
fetch('{PULS}?'+Math.floor(Date.now()/3e5)).then(r=>r.json()).then(j=>{{
const n=$('now'),e=j.episodes,last=e[e.length-1],stale=Date.now()/1e3-j.now.t>2700;
n.className='now '+(stale?'':j.now.ok?'ok':'bad');n.lastChild.textContent=stale?'Свежих данных нет с '+hm(j.now.t)+' по Москве':j.now.ok?'Сейчас открывается':'Сейчас не открывается, уже '+dur(j.now.t-last[0]);
let x='Проверено в '+hm(j.now.t)+' по Москве.';if(j.now.ok&&last)x+=' Последний раз пропадала с '+hm(last[0])+' до '+hm(last[1])+'.';if(j.now.ok&&j.next&&!stale)x+=' Следующий раз, если ритм сохранится, около '+hm(j.next)+'.';$('next').textContent=x;
const D=86400,Z=10800,box=$('days'),d0=t=>Math.floor((t+Z)/D)*D-Z;
for(let d=d0(j.now.t);d>=d0(j.from);d-=D){{const w=document.createElement('div');w.className='day';const c=e.filter(v=>v[1]>d&&v[0]<d+D),s=c.reduce((a,v)=>a+Math.min(v[1],d+D)-Math.max(v[0],d),0);
const h=document.createElement('div'),a=document.createElement('span'),b=document.createElement('span');a.textContent=new Date(d*1e3+36e5).toLocaleDateString('ru-RU',{{day:'numeric',month:'long',timeZone:'Europe/Moscow'}});b.textContent=c.length?'пропадала '+c.length+' '+(c.length%10==1&&c.length%100!=11?'раз':c.length%10>1&&c.length%10<5&&(c.length%100<10||c.length%100>20)?'раза':'раз')+', всего '+dur(s):'не пропадала';h.append(a,b);
const N='http://www.w3.org/2000/svg',g=document.createElementNS(N,'svg');g.setAttribute('viewBox','0 0 1440 34');g.setAttribute('preserveAspectRatio','none');
const r=(t0,t1,f)=>{{const q=document.createElementNS(N,'rect'),x0=(Math.max(t0,d)-d)/60,x1=(Math.min(t1,d+D)-d)/60;q.setAttribute('x',x0);q.setAttribute('width',Math.max(x1-x0,3));q.setAttribute('height',34);q.setAttribute('fill',f);g.append(q)}};
for(const v of j.seen)if(v[1]>d&&v[0]<d+D)r(v[0],v[1],'#1F3B2A');for(const v of c)r(v[0],v[1],'#F87171');
const k=document.createElement('div');k.className='hours';for(const t of ['00:00','06:00','12:00','18:00','24:00']){{const s=document.createElement('span');s.textContent=t;k.append(s)}}w.append(h,g,k);box.append(w)}}
}}).catch(()=>{{$('now').lastChild.textContent='Не удалось загрузить данные. Они лежат на github.com/noir-vpn/puls'}});
</script>"""
    return page("docs/wikipedia/index.html", "Википедия не открывается в России? Что сейчас, по минутам", "Википедия в России пропадает примерно раз в два часа. Открываем её каждые 20 секунд с домашнего интернета и показываем, что сейчас и когда ждать следующего раза.", body, "../", css=WIKI_CSS)


if __name__ == "__main__":
    main()
