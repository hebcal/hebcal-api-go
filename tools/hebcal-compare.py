#!/usr/bin/env python3
# Compares /hebcal on this service (GO, default :8082) with hebcal-web's (NODE,
# default :8080), for every cfg this service serves: json, fc, ics, csv, rss,
# e, e2 -- and the other RSS feeds: /shabbat?cfg=r, /sedrot/*.xml and
# /etc/{hdate,dafyomi,myomi}-*.xml.
#
#   python3 tools/hebcal-compare.py <file> [result.json]
#
# <file> holds one URL path per line, optionally in double quotes, as in
# hebcal-web/w53/hebcal-cfg-json or calendar-uniq-urls.txt. Each is fetched
# from both servers in parallel (J, default 8); a cfg not served here (rss, the
# HTML page) is skipped. Status codes must agree. A JSON or fc error's message
# is compared; other errors are HTML there and plain text here, so only the
# status is. A 200 is parsed by format into a header and a list of items --
# classic-API items, FullCalendar objects, VEVENTs, CSV rows, script lines --
# and items are matched as sets, by what they are, not by position: event
# order is not part of any of these formats. Differences are printed grouped
# by kind, and every differing URL is written to result.json (default
# /tmp/hebcal-diffs.json). LIMIT stops after that many URLs; SKIP skips some
# first.
#
# Masked, because they are documented divergences (docs/calendar-api.md), unless
# STRICT=1: Rosh Hashana's year in Hebrew (gematriya here, digits there); the
# month in a Mevarchim `hebrew` (hebcal-web leaves it in the locale); the
# typographic apostrophe in Yom Kippur Katan's memo; and a clock time one
# minute apart (noaa-go against @hebcal/core), counted as "minute"; a
# reading on a daily-learning row (@hebcal/leyning's HOLIDAY_IGNORE_FLAGS lacks
# DAILY_LEARNING, so hebcal-web gives "Psalms 1-9" the Rosh Chodesh reading);
# and the times of a year before 1900, whose zones are local mean time that
# hebcal-web rounds in UTC. In a feed, the parts the download feeds' renderer
# writes its own way (PRODID, X-LOTUS-CHARSET, the default colour, VTIMEZONE,
# the links' tracking parameters, the Omer's location UID, LOCATION and alarm) and the
# e/e2 timestamp; Yom Kippur Katan's emoji, which hebcal-go leaves out; and the
# series name hebcal-go leaves off a daily-learning title in e/e2.
import csv, datetime, io, json, os, re, sys, urllib.parse, urllib.request, urllib.error, collections
import xml.etree.ElementTree as ET
from concurrent.futures import ThreadPoolExecutor

GO = os.environ.get('GO', 'http://127.0.0.1:8082')
NODE = os.environ.get('NODE', 'http://127.0.0.1:8080')
J = int(os.environ.get('J', '8'))


def fetch(base, path):
    try:
        with urllib.request.urlopen(base + path, timeout=60) as r:
            return r.status, r.read().decode('utf-8', 'replace'), r.headers
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode('utf-8', 'replace'), e.headers
    except Exception as e:  # timeouts, resets
        return -1, str(e), {}


def parse_json(body):
    try:
        return json.loads(body)
    except ValueError:
        # JSONP
        if '(' in body and body.rstrip().endswith(')'):
            try:
                return json.loads(body[body.index('(') + 1:body.rstrip().rindex(')')])
            except ValueError:
                pass
        return {'_raw': body[:200]}


STRICT = os.environ.get('STRICT') == '1'
SERVED = {'json', 'fc', 'ics', 'csv', 'e', 'e2', 'rss'}
TRACKING = {'us', 'um', 'uc', 'utm_source', 'utm_medium', 'utm_campaign'}
URL = re.compile(r'https?://[^\s\\"]+')


def untrack(s):
    """Drops the tracking parameters from every URL in s."""
    def fix(m):
        u = urllib.parse.urlsplit(m.group(0))
        q = [(k, v) for k, v in urllib.parse.parse_qsl(u.query) if k not in TRACKING]
        return urllib.parse.urlunsplit(u._replace(query=urllib.parse.urlencode(q)))
    return URL.sub(fix, s)


ICS_DT = re.compile(r'^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)$')
ICS_HEADER_SKIP = {'PRODID', 'X-LOTUS-CHARSET', 'X-APPLE-CALENDAR-COLOR', 'VERSION', 'CALSCALE', 'METHOD'}


def parse_ics(body):
    """A feed as its calendar properties and one dict per VEVENT."""
    lines = body.replace('\r\n ', '').replace('\n ', '').replace('\r', '').split('\n')
    header, items, cur, depth = {}, [], None, []
    for line in lines:
        if not line:
            continue
        name, _, val = line.partition(':')
        if name == 'BEGIN':
            depth.append(val)
            if val == 'VEVENT':
                cur = {}
            continue
        if name == 'END':
            depth.pop()
            if val == 'VEVENT':
                items.append(cur)
                cur = None
            continue
        key = name.split(';')[0]
        if depth == ['VCALENDAR']:
            if STRICT or key not in ICS_HEADER_SKIP:
                header[key] = val
        elif cur is not None and depth[-1] == 'VEVENT' and key != 'DTSTAMP':
            if not STRICT:
                val = untrack(val)
            m = ICS_DT.match(val)
            if m:
                val = '%s-%s-%sT%s:%s:%s' % m.groups()
            cur[name] = val
        elif cur is not None and depth[-1] == 'VALARM':
            cur['VALARM.' + key] = val
    return header, items


def parse_csv(body):
    rows = list(csv.DictReader(io.StringIO(body.lstrip('\ufeff'))))
    return {}, rows


DEFINE = re.compile(r'^DefineEvent\((\d+),"(.*)","(.*)","",0,0\);$')


def parse_e(body):
    items = []
    for line in body.split('\n')[1:]:
        m = DEFINE.match(line)
        items.append({'d': m.group(1), 's': m.group(2), 'u': m.group(3)} if m else {'_raw': line})
    return {}, items


def parse_e2(body):
    lines = body.split('\n')
    try:
        start = lines.index('HEBCAL.eraw2=[') + 1
        end = next(i for i in range(start, len(lines)) if lines[i].startswith('{') and lines[i].endswith('}];') or lines[i] == '];')
    except (ValueError, StopIteration):
        return {'_raw': body[:200]}, []
    text = '[' + '\n'.join(lines[start:end + 1]).rstrip(';')
    try:
        return {'tail': '\n'.join(lines[end + 1:])}, json.loads(text)
    except ValueError:
        return {'_raw': text[:200]}, []


BARE_AMP = re.compile(r'&(?!(?:amp|lt|gt|quot|apos|#\d+|#x[0-9a-fA-F]+);)')
RSS_NS = {'atom': 'http://www.w3.org/2005/Atom', 'geo': 'http://www.w3.org/2003/01/geo/wgs84_pos#'}


def parse_rss(body):
    """An RSS feed as its channel header and items. hebcal-web writes titles
    and descriptions unescaped, so a bare & is escaped before parsing."""
    try:
        root = ET.fromstring(BARE_AMP.sub('&amp;', body).encode('utf-8'))
    except ET.ParseError as e:
        return {'_raw': 'XML: %s %s' % (e, body[:200])}, None
    ch = root.find('channel')
    if ch is None:
        return {'_raw': body[:200]}, None
    head = {}
    for el in ch:
        if el.tag == 'item':
            continue
        if el.tag == '{%s}link' % RSS_NS['atom']:
            head['self'] = el.get('href')
        elif el.tag != 'lastBuildDate':
            head[el.tag] = (el.text or '').strip()
    build = (ch.findtext('lastBuildDate') or '').strip()
    items = []
    for el in ch.findall('item'):
        it = {}
        for f in el:
            tag = f.tag.replace('{%s}' % RSS_NS['geo'], 'geo:')
            it[tag] = (f.text or '').strip()
            if f.tag == 'guid':
                it['guid.isPermaLink'] = f.get('isPermaLink')
        # an item dated by the build of its feed changes with every fetch
        if it.get('pubDate') == build:
            it['pubDate'] = 'BUILD'
        it['_rss'] = True
        items.append(it)
    return head, items


def parse(cfg, body):
    """A body as (header, items) for its format."""
    if cfg == 'rss':
        return parse_rss(body)
    if cfg == 'json':
        obj = parse_json(body)
        if not isinstance(obj, dict):
            return {'_raw': body[:200]}, None
        return obj, obj.pop('items', None)
    if cfg == 'fc':
        obj = parse_json(body)
        return ({}, obj) if isinstance(obj, list) else (obj, None)
    return {'ics': parse_ics, 'csv': parse_csv, 'e': parse_e, 'e2': parse_e2}[cfg](body)
RH = re.compile(r'(ראש השנה|רֹאשׁ הַשָּׁנָה) [^\s"]+')
MEV = re.compile(r'(מברכים חודש|מְבָרְכִים חוֹדֶשׁ) \S+')
TIME = re.compile(r'(\d{1,2}):(\d\d)')
minute_count = [0]


def normalize(it):
    """Masks the documented divergences in one item, in place."""
    for k, v in list(it.items()):
        if isinstance(v, str):
            v = RH.sub(r'\1 Y', v)
            if k in ('hebrew', 'title', 's', 'SUMMARY', 'Subject'):
                v = MEV.sub(r'\1 M', v)
            if k in ('Description', 'Subject'):
                # the CSV keeps commas (docs/csv.md); hebcal-web turns them
                # into semicolons in a description and drops them in a subject
                v = v.replace(';', ',') if k == 'Description' else v.replace(',', '')
            if k.lower() in ('memo', 'description') and 'Minor Day of Atonement' in v:
                v = v.replace('\u2019', "'")
            it[k] = v


def minutes(s):
    return [int(h) * 60 + int(m) for h, m in TIME.findall(s or '')]


def minute_apart(x, y):
    """True when two strings differ only in clock times a minute apart."""
    if not isinstance(x, str) or not isinstance(y, str):
        return False
    if TIME.sub('T', x) != TIME.sub('T', y):
        return False
    return all(abs(a - b) in (1, 719, 1439) or a == b for a, b in zip(minutes(x), minutes(y)))


NOT_LEARNING = {'holiday', 'parashat', 'roshchodesh', 'candles', 'havdalah',
                'zmanim', 'omer', 'mevarchim', 'molad', 'hebdate'}


I_ON = re.compile(r'([?&])i=on(&|$)')


def masked(k, x, y):
    """True for a field difference that is a documented divergence."""
    # RSS: an Israel calendar's links ask for the Israel schedule here even
    # without a location (hebcal-web reads Israel from the location only)
    if k == 'link' and '_rss' in x and isinstance(x.get(k), str) and \
            I_ON.sub(lambda m: m.group(1) if m.group(2) else '', x[k]).rstrip('?&') == y.get(k):
        return True
    cat = y.get('category') or x.get('category')
    if k == 'leyning' and x.get(k) is None and cat not in NOT_LEARNING:
        return True
    if k in ('date', 'title') and (y.get('date') or '')[:4] < '1900':
        return True
    # the download feeds' Omer: named for the location, alarmed at nightfall
    if str(x.get('UID', '')).startswith('hebcal-omer-') and \
            (k in ('UID', 'LOCATION') or k.startswith('VALARM.')):
        return True
    # e/e2: a daily-learning title is the brief one here ("Menachot 49", not
    # "Daf Yomi: Menachot 49")
    if k == 's' and x.get(k) and x.get(k) in (y.get(k) or ''):
        return True
    # hebcal-go gives Yom Kippur Katan no emoji
    if k == 'emoji' and x.get(k) is None and y.get('title') == 'Yom Kippur Katan':
        return True
    return minute_apart(x.get(k), y.get(k))


ANCHOR = re.compile(r'#(\d{8})-(.*)$')


def unshift_guid_dates(go, node):
    """hebcal-web dates an untimed item's guid anchor (and the dt= of an item
    without a page) by the New York midnight of its day read in the
    location's zone -- the day before, west of New York. Here they carry the
    event's own date. An anchor's dates are moved together, so a two-day Rosh
    Chodesh stays two items."""
    def dates(items):
        d = collections.defaultdict(set)
        for it in items:
            m = ANCHOR.search(it.get('guid') or '')
            if m:
                d[m.group(2)].add(m.group(1))
        return d
    def next_day(d):
        return (datetime.date(int(d[:4]), int(d[4:6]), int(d[6:])) + datetime.timedelta(days=1)).strftime('%Y%m%d')
    want, have = dates(go), dates(node)
    shifted = {k for k, v in have.items() if v != want.get(k) and {next_day(d) for d in v} == want.get(k)}
    dash = lambda d: '%s-%s-%s' % (d[:4], d[4:6], d[6:])
    for it in node:
        m = ANCHOR.search(it.get('guid') or '')
        if not m or m.group(2) not in shifted:
            continue
        old = m.group(1)
        new = next_day(old)
        for k in ('guid', 'link'):
            if it.get(k):
                it[k] = it[k].replace('#' + old + '-', '#' + new + '-').replace('dt=' + dash(old), 'dt=' + dash(new))


def item_key(it):
    # what an item is, independent of the fields that may differ
    if '_rss' in it:
        # the guid's day and anchor; a title's clock time may be a minute off
        guid = it.get('guid') or ''
        return (it.get('category'), guid.split('#')[-1] if '#' in guid else TIME.sub('T', it.get('title') or ''))
    if 'UID' in it:
        start = next((v for k, v in it.items() if k.startswith('DTSTART')), '')
        return (start[:10], it.get('SUMMARY'))
    if 'Subject' in it:
        return (it.get('Start Date'), it.get('Subject'))
    if 'd' in it:
        # a daily-learning line is told apart by its link, as its title may differ
        return (str(it.get('d')), it.get('u') if 'sefaria' in (it.get('u') or '') else TIME.sub('T', it.get('s') or ''))
    if 'start' in it:
        return (it.get('start', '')[:10], it.get('className'), it.get('title'))
    if 'SUMMARY' in it:
        return (it.get('SUMMARY'),)
    return (it.get('date', '')[:10], it.get('category'), it.get('title_orig') or it.get('title'))


def group(items):
    out = collections.defaultdict(list)
    for x in items:
        out[item_key(x)].append(x)
    return out


def classify(a, ia, b, ib):
    """Returns a list of (kind, detail) for the differences between two bodies,
    each a header and its items."""
    out = []
    for k in ('date', 'version'):
        a.pop(k, None)
        b.pop(k, None)
    for k in sorted(set(a) | set(b)):
        if a.get(k) != b.get(k):
            if not STRICT and k == 'link' and masked(k, dict(a, _rss=1), b):
                continue
            out.append(('header.' + k, (a.get(k), b.get(k))))
    if ia is None or ib is None:
        if ia != ib:
            out.append(('items-missing', (ia is None, ib is None)))
        return out
    if not STRICT:
        for x in ia + ib:
            normalize(x)
    ga, gb = group(ia), group(ib)
    ka = collections.Counter({k: len(v) for k, v in ga.items()})
    kb = collections.Counter({k: len(v) for k, v in gb.items()})
    if ka != kb:
        out.append(('items-count', (len(ia), len(ib),
                    list((ka - kb).elements())[:5], list((kb - ka).elements())[:5])))
    pairs = [p for k in ga if k in gb for p in zip(ga[k], gb[k])]
    for x, y in pairs:
        if x == y:
            continue
        for k in sorted(set(x) | set(y)):
            if x.get(k) != y.get(k):
                if not STRICT and masked(k, x, y):
                    minute_count[0] += 1
                    continue
                cat = y.get('category') or x.get('category') or y.get('className')
                out.append(('item.%s[%s]' % (k, cat), (item_key(x), x.get(k), y.get(k))))
    return out


def query_cfg(path):
    u = urllib.parse.urlsplit(path)
    q = urllib.parse.parse_qs(u.query)
    cfg = (q.get('cfg') or [''])[0]
    if u.path.startswith('/shabbat'):
        return 'rss' if cfg == 'r' else ''
    if u.path.startswith(('/sedrot/', '/etc/')):
        return 'rss' if u.path.endswith('.xml') else ''
    return cfg


def compare(path):
    cfg = query_cfg(path)
    if cfg not in SERVED:
        return path, None
    if not STRICT and re.search(r'[?&]mm=[12]', path):
        return path, []  # Hebrew-month mode is not supported, by design
    sg, bg, hg = fetch(GO, path)
    sn, bn, hn = fetch(NODE, path)
    if sg == 200 and sn == 400 and 'Calendar contains no events' in bg and not STRICT:
        return path, []  # an empty feed is the download feeds' placeholder here
    if sg != sn:
        return path, [('status', (sg, sn, bg[:150], bn[:150]))]
    if sg != 200:
        if cfg not in ('json', 'fc'):
            return path, []
        ea, eb = parse_json(bg).get('error'), parse_json(bn).get('error')
        if not STRICT and eb and ea:
            eb = eb.replace('; did you forget to import @hebcal/locales?', '')
        return path, ([] if ea == eb else [('error-msg', (ea, eb))])
    out = []
    for h in ('Content-Disposition',):
        if hg.get(h) != hn.get(h):
            out.append(('http.' + h, (hg.get(h), hn.get(h))))
    (a, ia), (b, ib) = parse(cfg, bg), parse(cfg, bn)
    if not STRICT and re.match(r'/sedrot/(index|israel)-(s|ashkenazi|ashkenazi_romanian)\.xml', path) and ia and ib:
        # dayjs has no such locale, so hebcal-web names the month in Hebrew
        for it in ia + ib:
            it['title'] = re.sub(r' - (\d+) \S+ (\d{4})$', r' - \1 M \2', it.get('title', ''))
            it['guid'] = re.sub(r'-(\d+)(?:-[a-z]+)?-(\d{4})$', r'-\1-M-\2', it.get('guid', ''))
    if not STRICT and cfg == 'rss' and ia and ib:
        unshift_guid_dates(ia, ib)
    if not STRICT and path.startswith('/shabbat') and ia and ib and \
            not re.search(r'[?&](geonameid|zip|city|latitude|lat|geo)=', path):
        # hebcal-web adds Kiddush Levana only for a location the query names,
        # not for its New York default
        ia[:] = [it for it in ia if it.get('category') != 'zmanim']
    if not STRICT and re.match(r'/etc/(dafyomi|myomi)-(s|ashkenazi|ashkenazi_romanian)\.xml', path) and ia and ib:
        # the same dayjs fallback names the weekday and month in Hebrew there
        for it in ia + ib:
            it['description'] = 'DATE'
    if not STRICT and re.match(r'/etc/hdate-he-x-nonikud\.xml', path, re.I) and ia and ib:
        # the date in Hebrew letters here, digits and a Hebrew month there
        for it in ia + ib:
            it['title'] = it['description'] = 'HEBREW-DATE'
    return path, out + classify(a, ia, b, ib)


def main():
    paths = []
    with open(sys.argv[1]) as f:
        for line in f:
            p = line.strip().strip('"')
            if p:
                paths.append(p)
    skip = int(os.environ.get('SKIP', '0'))
    limit = int(os.environ.get('LIMIT', '0'))
    paths = paths[skip:]
    if limit:
        paths = paths[:limit]
    kinds = collections.Counter()
    examples = collections.defaultdict(list)
    diffs = []
    same = skipped = 0
    with ThreadPoolExecutor(J) as ex:
        for path, d in ex.map(compare, paths):
            if d is None:
                skipped += 1
                continue
            if not d:
                same += 1
                continue
            diffs.append({'path': path, 'diffs': [[k, v] for k, v in d]})
            seen = set()
            for k, v in d:
                if k in seen:
                    continue
                seen.add(k)
                kinds[k] += 1
                if len(examples[k]) < 3:
                    examples[k].append((path, v))
    print('urls %d  skipped %d  same %d  differ %d  (masked minute diffs: %d fields)' %
          (len(paths), skipped, same, len(diffs), minute_count[0]))
    for k, n in kinds.most_common():
        print('\n== %s  (%d urls)' % (k, n))
        for path, v in examples[k]:
            print('  ', path)
            print('     ', json.dumps(v, ensure_ascii=False)[:600])
    out = sys.argv[2] if len(sys.argv) > 2 else '/tmp/hebcal-diffs.json'
    with open(out, 'w') as f:
        json.dump(diffs, f, ensure_ascii=False, indent=1)


if __name__ == '__main__':
    main()
