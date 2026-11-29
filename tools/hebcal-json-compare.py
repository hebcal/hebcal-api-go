#!/usr/bin/env python3
# Compares /hebcal?cfg=json on this service (GO, default :8082) with
# hebcal-web's (NODE, default :8080):
#
#   python3 tools/hebcal-json-compare.py <file> [result.json]
#
# <file> holds one URL path per line, optionally in double quotes, as in
# hebcal-web/w53/hebcal-cfg-json. Each is fetched from both servers in parallel
# (J, default 8). Status codes must agree; a 200's JSON is compared with `date`
# and `version` removed, and an error's `error` message is compared as is.
# Differences are printed grouped by kind, and every differing URL is written
# to result.json (default /tmp/hebcal-json-diffs.json) with both bodies' first
# differing item. LIMIT stops after that many URLs; SKIP skips some first.
#
# Masked, because they are documented divergences (docs/calendar-api.md), unless
# STRICT=1: Rosh Hashana's year in Hebrew (gematriya here, digits there); the
# month in a Mevarchim `hebrew` (hebcal-web leaves it in the locale); the
# typographic apostrophe in Yom Kippur Katan's memo; and a clock time one
# minute apart (noaa-go against @hebcal/core), counted as "minute"; a
# reading on a daily-learning row (@hebcal/leyning's HOLIDAY_IGNORE_FLAGS lacks
# DAILY_LEARNING, so hebcal-web gives "Psalms 1-9" the Rosh Chodesh reading);
# and the times of a year before 1900, whose zones are local mean time that
# hebcal-web rounds in UTC.
import json, os, re, sys, urllib.request, urllib.error, collections
from concurrent.futures import ThreadPoolExecutor

GO = os.environ.get('GO', 'http://127.0.0.1:8082')
NODE = os.environ.get('NODE', 'http://127.0.0.1:8080')
J = int(os.environ.get('J', '8'))


def fetch(base, path):
    try:
        with urllib.request.urlopen(base + path, timeout=60) as r:
            return r.status, r.read().decode('utf-8', 'replace')
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode('utf-8', 'replace')
    except Exception as e:  # timeouts, resets
        return -1, str(e)


def parse(body):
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
RH = re.compile(r'(ראש השנה|רֹאשׁ הַשָּׁנָה) [^\s"]+')
MEV = re.compile(r'^(מברכים חודש) .*$')
TIME = re.compile(r'(\d{1,2}):(\d\d)')
minute_count = [0]


def normalize(it):
    """Masks the documented divergences in one item, in place."""
    for k, v in list(it.items()):
        if isinstance(v, str):
            v = RH.sub(r'\1 Y', v)
            if k == 'hebrew':
                v = MEV.sub(r'\1 M', v)
            if k == 'memo' and 'Minor Day of Atonement' in v:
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


def masked(k, x, y):
    """True for a field difference that is a documented divergence."""
    cat = y.get('category') or x.get('category')
    if k == 'leyning' and x.get(k) is None and cat not in NOT_LEARNING:
        return True
    if k in ('date', 'title') and (y.get('date') or '')[:4] < '1900':
        return True
    return minute_apart(x.get(k), y.get(k))


def item_key(it):
    # what an item is, independent of the fields that may differ
    return (it.get('date', '')[:10], it.get('category'), it.get('title_orig') or it.get('title'))


def classify(a, b):
    """Returns a list of (kind, detail) for the differences between two bodies."""
    out = []
    for k in ('date', 'version'):
        a.pop(k, None)
        b.pop(k, None)
    ia, ib = a.pop('items', None), b.pop('items', None)
    for k in sorted(set(a) | set(b)):
        if a.get(k) != b.get(k):
            out.append(('header.' + k, (a.get(k), b.get(k))))
    if ia is None or ib is None:
        if ia != ib:
            out.append(('items-missing', (ia is None, ib is None)))
        return out
    if len(ia) != len(ib):
        ka = collections.Counter(item_key(x) for x in ia)
        kb = collections.Counter(item_key(x) for x in ib)
        out.append(('items-count', (len(ia), len(ib),
                    list((ka - kb).elements())[:5], list((kb - ka).elements())[:5])))
        # still compare the items both have
        mb = {item_key(x): x for x in ib}
        pairs = [(x, mb[item_key(x)]) for x in ia if item_key(x) in mb]
    else:
        pairs = list(zip(ia, ib))
    for x, y in pairs:
        if not STRICT:
            normalize(x)
            normalize(y)
        if x == y:
            continue
        for k in sorted(set(x) | set(y)):
            if x.get(k) != y.get(k):
                if not STRICT and masked(k, x, y):
                    minute_count[0] += 1
                    continue
                cat = y.get('category') or x.get('category')
                out.append(('item.%s[%s]' % (k, cat), (x.get('title'), x.get(k), y.get(k))))
    return out


def compare(path):
    if not STRICT and re.search(r'[?&]mm=[12]', path):
        return path, []  # Hebrew-month mode is not supported, by design
    sg, bg = fetch(GO, path)
    sn, bn = fetch(NODE, path)
    if sg != sn:
        return path, [('status', (sg, sn, bg[:150], bn[:150]))]
    a, b = parse(bg), parse(bn)
    if sg != 200:
        ea, eb = a.get('error'), b.get('error')
        return path, ([] if ea == eb else [('error-msg', (ea, eb))])
    return path, classify(a, b)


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
    same = 0
    with ThreadPoolExecutor(J) as ex:
        for path, d in ex.map(compare, paths):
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
    print('urls %d  same %d  differ %d  (masked minute diffs: %d fields)' %
          (len(paths), same, len(diffs), minute_count[0]))
    for k, n in kinds.most_common():
        print('\n== %s  (%d urls)' % (k, n))
        for path, v in examples[k]:
            print('  ', path)
            print('     ', json.dumps(v, ensure_ascii=False)[:600])
    out = sys.argv[2] if len(sys.argv) > 2 else '/tmp/hebcal-json-diffs.json'
    with open(out, 'w') as f:
        json.dump(diffs, f, ensure_ascii=False, indent=1)


if __name__ == '__main__':
    main()
