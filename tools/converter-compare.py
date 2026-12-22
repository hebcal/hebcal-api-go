#!/usr/bin/env python3
# Compares the /converter HTML page of this service (GO, default :8082) with
# hebcal-web's (NODE, default :8080):
#
#   python3 tools/converter-compare.py              # the built-in sweep
#   python3 tools/converter-compare.py QUERY...     # these query strings only
#
# The sweep crosses dates from Hebrew year 1 to Gregorian 9999 with before and
# after sunset, Israel and the Diaspora, and every locale, and adds the edge
# cases and errors in EDGE. Both servers must have the same "today" (run Node
# with TZ=America/New_York).
#
# The pages are compared as documents: every tag, its attributes, and the text,
# outside <script> and <style>. Masked: comments, the footer's date, the
# sign-in link (hebcal-web has it only when a login provider is configured),
# and the wording of a 400's message. A Hebrew page's numbers are written in
# Hebrew letters here, and its ashkenazi_romanian Omer has no English ordinals,
# so hebcal-web's are converted before comparing. EXPECTED
# lists the URLs known to differ; each must still differ.
import collections, concurrent.futures, difflib, itertools, os, random, re, sys
import urllib.error, urllib.request
from urllib.parse import quote as _quote
from html.parser import HTMLParser
GO = os.environ.get('GO', 'http://127.0.0.1:8082') + '/converter?'
NODE = os.environ.get('NODE', 'http://127.0.0.1:8080') + '/converter?'
LOCALES = ['', 's', 'a', 'h', 'ah', 'sh', 'he-x-NoNikud', 'fi', 'fr', 'de', 'hu', 'nl', 'pl',
           'pt', 'ro', 'ashkenazi_romanian', 'ru', 'es', 'uk']
VOID = {'meta', 'link', 'br', 'input', 'col'}
HEADERS = ['Cache-Control', 'Content-Type', 'Link', 'X-XSS-Protection', 'Content-Security-Policy']

class Doc(HTMLParser):
    def __init__(self, body):
        super().__init__()
        self.out, self.skip, self.login = [], None, 0
        self.feed(body)
    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == 'ul' and a.get('class') == 'navbar-nav ms-2 d-print-none':
            self.login = 1
        if self.login or tag in ('script', 'style'):
            self.skip = self.skip or tag
            return
        if tag == 'time' and self.out and self.out[-1] == '<li>':
            a = {}
            self.skip = 'time'
        self.out.append('<%s%s>' % (tag, ''.join(' %s=%r' % kv for kv in sorted(a.items()))))
    def handle_endtag(self, tag):
        if self.login:
            if tag == 'ul':
                self.login, self.skip = 0, None
            return
        if self.skip:
            if tag == self.skip:
                self.skip = None
            return
        if tag not in VOID:
            self.out.append('</%s>' % tag)
    def handle_data(self, data):
        text = ' '.join(data.split())
        if text and not self.skip:
            self.out.append(text)

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None
opener = urllib.request.build_opener(NoRedirect)

def quote(qs):
    return _quote(qs, safe='=&;%')

def fetch(url):
    try:
        with opener.open(url, timeout=30) as r:
            return r.status, r.read().decode(), r.headers
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode('utf-8', 'replace'), e.headers

def tokens(status, body):
    out = Doc(body).out
    if status == 400:
        i = next((i for i, t in enumerate(out) if 'alert-danger' in t), None)
        if i is not None:
            out[i + 3] = 'MESSAGE'
    return out

def letters(n):
    out = ''
    for value, letter in ((400, 'ת'), (300, 'ש'), (200, 'ר'), (100, 'ק')):
        while n >= value:
            out, n = out + letter, n - value
    if n in (15, 16):
        return out + 'ט' + 'וז'[n - 15]
    return out + '-יכלמנסעפצ'[n // 10].strip('-') + '-אבגדהוזחט'[n % 10].strip('-')

def gematriya(n):
    """n in Hebrew letters; the thousands are left out for the present ones."""
    thousands, out = n // 1000, letters(n % 1000)
    if out:
        out = out + '׳' if len(out) == 1 else out[:-1] + '״' + out[-1]
    return (letters(thousands) + '׳' if thousands not in (0, 5) else '') + out

HEB_MONTHS = set('ניסן אייר איר סיון סיוון תמוז אב אלול תשרי חשון חשוון כסלו טבת שבט אדר'.split())
# "26 טֵבֵת, 5786", or the day and month alone
HEB_DATE = re.compile('(?<!\\d)(\\d{1,2}) ([\\u0590-\\u05ea]+)( [אב]׳)?(?:, (\\d+))?')

def lettered(text):
    """hebcal-web's text with the numbers of its Hebrew dates in letters."""
    def date(m):
        month = re.sub('[\\u0591-\\u05c7]', '', m[2])
        year = gematriya(int(m[4])) if m[4] else ''
        if month not in HEB_MONTHS:
            return m[0]
        return gematriya(int(m[1])) + ' ' + m[2] + (m[3] or '') + (year and ' ' + year)
    text = HEB_DATE.sub(date, text)
    return re.sub('((?:רֹאשׁ הַשָּׁנָה|ראש השנה) )(\\d{4})$', lambda m: m[1] + gematriya(int(m[2])), text)

# Why each of these URLs is expected to differ is in docs/converter.md.
EXPECTED = {
    'gd=29&gm=2&gy=0&g2h=1',
    'gd=8&gm=9&gy=1752&g2h=1',
    'h2g=1&hy=6260&hm=Elul&hd=29',
    'gd=5&gm=7&gy=2026&lg=xx&g2h=1',
    'gd=1&gm=1&gy=2024&g2h=1&lg=%3Cb%3E',
}

def compare(qs):
    sg, bg, hg = fetch(GO + quote(qs))
    sn, bn, hn = fetch(NODE + quote(qs))
    if sg != sn:
        return qs, ['status: node %s, go %s' % (sn, sg)]
    if sg == 302:
        lg, ln = (re.sub(r'^https?://[^/]+', '', h['Location']) for h in (hg, hn))
        return qs, [] if lg == ln else ['Location: node %s, go %s' % (ln, lg)]
    diff = []
    for name in HEADERS:
        g, n = (re.sub(r'nonce-[\w-]+', 'NONCE', h.get(name) or '') for h in (hg, hn))
        if g != n:
            diff.append('%s: node %r, go %r' % (name, n, g))
    a, b = tokens(sn, bn), tokens(sg, bg)
    if re.search('lg=(h|he-x-NoNikud)(&|$)', qs):
        a = [lettered(t) for t in a]
    if 'lg=ashkenazi_romanian' in qs:
        a = [re.sub(r'(\d+)(st|nd|rd|th) ziuă', r'\1. ziuă', t) for t in a]
    diff += [l for l in difflib.unified_diff(a, b, 'node', 'go', n=0, lineterm='') if l[:2] not in ('--', '++', '@@')]
    return qs, diff

EDGE = '''
h2g=1&hy=1&hm=Tishrei&hd=1
h2g=1&hy=1&hm=Tishrei&hd=2
gd=8&gm=9&gy=-3760&g2h=1
gd=7&gm=9&gy=-3760&g2h=1
gd=6&gm=9&gy=-3760&g2h=1
gd=6&gm=9&gy=-3761&g2h=1
gd=29&gm=2&gy=1700&g2h=1
gd=28&gm=2&gy=1700&g2h=1
gd=28&gm=2&gy=1700&g2h=1&gs=on
gd=1&gm=3&gy=1700&g2h=1
gd=29&gm=2&gy=1600&g2h=1
gd=29&gm=2&gy=-4&g2h=1
gd=29&gm=2&gy=-100&g2h=1
gd=29&gm=2&gy=0&g2h=1
gd=1&gm=1&gy=0&g2h=1
gd=1&gm=1&gy=1&g2h=1
gd=31&gm=12&gy=99&g2h=1
gd=2&gm=9&gy=1752&g2h=1
gd=8&gm=9&gy=1752&g2h=1
gd=14&gm=9&gy=1752&g2h=1&gs=on
gd=31&gm=12&gy=9999&g2h=1&gs=on
gd=1&gm=1&gy=10000&g2h=1
gd=29&gm=2&gy=2024&g2h=1
gd=29&gm=2&gy=2000&g2h=1&lg=ru
gd=29&gm=2&gy=2100&g2h=1
gd=31&gm=4&gy=2024&g2h=1
gd=0&gm=4&gy=2024&g2h=1
gd=1&gm=13&gy=2024&g2h=1
gd=x&gm=1&gy=2024&g2h=1
gd=1&gm=1&g2h=1
date=2011-06-02&g2h=1
date=2011-6-2&g2h=1
date=0099-06-02&g2h=1
date=2026-13-01&g2h=1
date=1700-02-29&g2h=1
h2g=1&hy=13760&hm=Tevet&hd=30
h2g=1&hy=13761&hm=Tevet&hd=1
h2g=1&hy=32000&hm=Tevet&hd=1
h2g=1&hy=32001&hm=Tevet&hd=1
h2g=1&hy=0&hm=Tevet&hd=1
h2g=1&hy=5787&hm=Foo&hd=1
h2g=1&hy=5787&hm=&hd=1
h2g=1&hy=5787&hm=Tevet&hd=30
h2g=1&hy=5786&hm=Adar2&hd=14
h2g=1&hy=5784&hm=Adar1&hd=30
h2g=1&hy=5784&hm=Adar1&hd=30&i=on&lg=h
h2g=1&hy=5784&hm=Adar&hd=30
h2g=1&hy=5785&hm=Cheshvan&hd=30
h2g=1&hy=5786&hm=Kislev&hd=30&lg=fr
gd=9&gm=12&gy=2026&gs=on&g2h=1
h2g=1&hy=5787&hm=Shvat&hd=15
h2g=1&hy=5787&hm=Tishrei&hd=1
h2g=1&hy=5787&hm=Tishrei&hd=1&lg=h
h2g=1&hy=5787&hm=Tishrei&hd=1&lg=de
h2g=1&hy=5512&hm=Tishrei&hd=15
h2g=1&hy=5513&hm=Tishrei&hd=15
h2g=1&hy=6260&hm=Elul&hd=29
h2g=1&hy=6261&hm=Tishrei&hd=1
h2g=1&hy=5787&hm=Av&hd=1&ndays=7
start=2026-01-01&end=2026-01-05
start=2026-01-01&end=2026-01-01
start=2026-01-01
gd=5&gm=7&gy=2026&g2h=1&cfg=html
gd=5&gm=7&gy=2026&g2h=1&cfg=
gd=5&gm=7&gy=2026&g2h=1&strict=1
gd=5;gm=7;gy=2026;g2h=1
gd=5&gd=6&gm=7&gy=2026&g2h=1
gd=5&gm=7&gy=2026&g2h=1&gs=1
gd=5&gm=7&gy=2026&g2h=1&gs=off
gd=5&gm=7&gy=2026&g2h=1&i=1
gd=5&gm=7&gy=2026&g2h=1&i=off
gd=5&gm=7&gy=2026
gd=5&gm=7&gy=2026&lg=xx&g2h=1
hd=5&hm=Tevet&hy=5787
hd=5&hm=Tevet&hy=5787&h2g=
gd=<script>&gm=1&gy=2024&g2h=1
gd=1&gm=1&gy=2024&g2h=1&lg=%3Cb%3E
strict=1&g2h=1
g2h=1
h2g=1
gs=on
lg=h
lg=h&utm_source=x
i=on
'''.split('\n')

def sweep():
    out = [l for l in EDGE if l]
    rnd = random.Random(5787)
    grid = lambda: itertools.product(('', '&gs=on'), ('', '&i=on'))
    # every day of a leap year and a common year, two locales each
    for year in (2026, 2024):
        for m, d in itertools.product(range(1, 13), range(1, 29)):
            gs, il = rnd.choice(('', '&gs=on')), rnd.choice(('', '&i=on'))
            out.append('gd=%d&gm=%d&gy=%d%s%s&g2h=1&lg=%s' % (d, m, year, gs, il, rnd.choice(LOCALES)))
    # every locale on a holiday, a holiday week, Chanukah, Omer, Rosh Chodesh
    for lg, (gy, gm, gd) in itertools.product(LOCALES, ((2026, 9, 26), (2026, 9, 29), (2026, 12, 6),
            (2027, 4, 29), (2027, 6, 12), (2026, 6, 16), (2024, 2, 9), (2025, 3, 14), (70, 8, 4), (3500, 5, 1))):
        for gs, il in grid():
            out.append('gd=%d&gm=%d&gy=%d%s%s&g2h=1&lg=%s' % (gd, gm, gy, gs, il, lg))
    # the ancient past to the far future
    for lo, hi, n in ((-3759, 0, 250), (1, 1200, 250), (1201, 1752, 250), (1753, 2499, 500), (2500, 9999, 250)):
        for _ in range(n):
            gs, il = rnd.choice(('', '&gs=on')), rnd.choice(('', '&i=on'))
            out.append('gd=%d&gm=%d&gy=%d%s%s&g2h=1&lg=%s' % (rnd.randint(1, 28), rnd.randint(1, 12),
                rnd.randint(lo, hi), gs, il, rnd.choice(LOCALES)))
    for _ in range(500):
        out.append('hd=%d&hm=%s&hy=%d%s&h2g=1&lg=%s' % (rnd.randint(1, 29), rnd.choice(['Nisan', 'Iyyar',
            'Sivan', 'Tamuz', 'Av', 'Elul', 'Tishrei', 'Cheshvan', 'Kislev', 'Tevet', 'Shvat', 'Adar',
            'Adar1', 'Adar2']), rnd.randint(1, 13759), rnd.choice(('', '&i=on')), rnd.choice(LOCALES)))
    return out

if __name__ == '__main__':
    queries = sys.argv[1:] or sweep()
    limit = int(os.environ.get('SHOW', 25))
    kinds = collections.Counter()
    bad = 0
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        for qs, diff in pool.map(compare, queries):
            if qs in EXPECTED and len(queries) > 1:
                diff = [] if diff else ['expected a difference, found none']
            if not diff:
                continue
            bad += 1
            kinds.update(l for l in diff)
            if bad <= limit:
                print(qs)
                for l in diff[:12]:
                    print('   ', l)
    print('%d URLs, %d differ' % (len(queries), bad))
    for l, n in kinds.most_common(30 if bad else 0):
        print('%5d %s' % (n, l))
    sys.exit(1 if bad else 0)
