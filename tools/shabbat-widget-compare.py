#!/usr/bin/env python3
# Compares the /shabbat widgets (cfg=i, i2, j) on this service (GO, default
# :8082) with hebcal-web's (NODE, default :8080) for every query string in a
# file:
#
#   python3 tools/shabbat-widget-compare.py tools/shabbat-widget-cases.txt
#
# Each line is a query string, optionally preceded by "Referer=<url> " to send
# that header. A cfg=j body is turned back into its HTML first. The two bodies
# are compared as a stream of HTML tokens (tags with their unescaped
# attributes, and text), so an entity spelled differently -- html/template
# writes "+" as &#43; -- is not a difference. Also compared: the status, the
# Content-Type of a 200, and that both or neither carry an ETag and Expires.
# Masked, because it is known: a time one minute apart (counted as
# "minute"; TIMES=1 shows them).
import os, sys, re, json, urllib.request
from html.parser import HTMLParser

GO = os.environ.get('GO', 'http://127.0.0.1:8082') + '/shabbat?'
NODE = os.environ.get('NODE', 'http://127.0.0.1:8080') + '/shabbat?'
SHOW_TIMES = os.environ.get('TIMES') == '1'


def fetch(u, headers):
    req = urllib.request.Request(u, headers=headers)
    try:
        with urllib.request.urlopen(req) as r:
            return r.status, r.read().decode('utf-8'), r.headers
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode('utf-8', 'replace'), e.headers


class Tokens(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.out = []

    def handle_starttag(self, tag, attrs):
        self.out.append(('<', tag, tuple(attrs)))

    def handle_endtag(self, tag):
        self.out.append(('>', tag))

    def handle_data(self, data):
        if self.out and self.out[-1][0] == 't':
            self.out[-1] = ('t', self.out[-1][1] + data)
        else:
            self.out.append(('t', data))

    def handle_decl(self, decl):
        self.out.append(('!', decl))


def unscript(body):
    lines = []
    for line in body.split('\n'):
        if line == '':
            continue
        m = re.fullmatch(r'document\.write\((".*")\);', line)
        if not m:
            raise ValueError('not a document.write line: ' + line[:80])
        lines.append(json.loads(m.group(1)))
    return '\n'.join(lines)


def tokens(body):
    p = Tokens()
    p.feed(body)
    p.close()
    return p.out


TIME = re.compile(r'(\d{1,2}):(\d\d)')


def minute_apart(a, b):
    """Two tokens that differ only in times (or ISO times) a minute apart."""
    sa, sb = repr(a), repr(b)
    ta, tb = TIME.findall(sa), TIME.findall(sb)
    if len(ta) != len(tb) or TIME.sub('', sa) != TIME.sub('', sb):
        return False
    for (h1, m1), (h2, m2) in zip(ta, tb):
        d = abs((int(h1) * 60 + int(m1)) - (int(h2) * 60 + int(m2)))
        if d > 1 and d < 719:
            return False
    return True


stats = {'urls': 0, 'same': 0, 'minute': 0, 'diff': 0}


def compare(line):
    headers = {}
    qs = line
    if line.startswith('Referer='):
        ref, qs = line.split(' ', 1)
        headers['Referer'] = ref[len('Referer='):]
    stats['urls'] += 1
    sg, bg, hg = fetch(GO + qs, headers)
    sn, bn, hn = fetch(NODE + qs, headers)
    if sg != sn:
        print('STATUS', line, 'go', sg, bg[:80].strip(), 'node', sn)
        stats['diff'] += 1
        return
    if sg != 200:
        stats['same'] += 1
        return
    bad = []
    ctg, ctn = hg.get('Content-Type', ''), hn.get('Content-Type', '')
    if ctg.lower() != ctn.lower():
        bad.append('content-type go %r node %r' % (ctg, ctn))
    for h in ('ETag', 'Expires', 'Cache-Control'):
        if (hg.get(h) is None) != (hn.get(h) is None):
            bad.append('%s go %r node %r' % (h, hg.get(h), hn.get(h)))
    if 'javascript' in ctn:
        bg, bn = unscript(bg), unscript(bn)
    tg, tn = tokens(bg), tokens(bn)
    minute = False
    if len(tg) != len(tn):
        bad.append('token count go %d node %d' % (len(tg), len(tn)))
    for a, b in zip(tg, tn):
        if a == b:
            continue
        if minute_apart(a, b):
            minute = True
            if SHOW_TIMES:
                print('TIME', line, a, b)
            continue
        bad.append('go   %r\n    node %r' % (a, b))
        break
    if bad:
        stats['diff'] += 1
        print('DIFF', line)
        for b in bad:
            print('   ', b)
    elif minute:
        stats['minute'] += 1
    else:
        stats['same'] += 1


for path in sys.argv[1:]:
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line and not line.startswith('#'):
                compare(line)
print(stats)
