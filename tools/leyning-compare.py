#!/usr/bin/env python3
# Compares /leyning?cfg=json on this service (GO, default :8082) with
# hebcal-web's (NODE, default :8080, or a comma-separated list of servers).
#
#   python3 tools/leyning-compare.py [from-year to-year [step]]
#
# Asks for every day of each step-th Gregorian year (default 1980 2060 1), in
# half years, on both schedules, and for the edge cases below. The two bodies
# must be the same JSON, in any key order, but for the "date" each was rendered
# at and the "note2" that docs/torah-readings.md lists; an error must have the
# same status and message.
import collections, itertools, json, os, re, sys, urllib.request, urllib.error
from concurrent.futures import ThreadPoolExecutor

GO = os.environ.get('GO', 'http://127.0.0.1:8082')
NODE = os.environ.get('NODE', 'http://127.0.0.1:8080').split(',')
J = int(os.environ.get('J', '8'))
# A second remark, on one triennial Haftarah, that this service leaves out.
NOTE2 = re.compile(r'"note2":"[^"]*",')


def normalize(body):
    """The body as JSON with sorted keys, without "date", "version" and "note2"."""
    obj = json.loads(NOTE2.sub('', body))
    del obj['date']
    obj.pop('version', None)  # only one side has it
    return json.dumps(obj, sort_keys=True, ensure_ascii=False, separators=(',', ':'))

CASES = [
    '',
    'date=2026-07-18',                       # no cfg
    'cfg=xml&date=2026-07-18',
    'cfg=json',
    'cfg=json&start=2026-07-18',
    'cfg=json&end=2026-07-18',
    'cfg=json&date=bogus',
    'cfg=json&start=2026-07-18&end=bogus',
    'cfg=json&date=2026-07-18&start=2026-07-25',  # date= does not fill in end=
    'cfg=json&date=2026-07-18&start=2026-07-25&end=2026-07-25',
    'cfg=json&date=2026-07-18T12:00:00Z',
    'cfg=json&date=2026-13-41',              # rolls over
    'cfg=json&date=2026-02-30',
    'cfg=json&start=2026-07-18&end=2026-07-01',   # end before start
    'cfg=json&start=2026-01-01&end=2030-01-01',   # capped
    'cfg=json&date=2026-07-19',              # nothing read
    'cfg=json&date=2026-07-18&triennial=off',
    'cfg=json&date=2026-07-18&triennial=0',
    'cfg=json&date=2026-09-26&i=on',
    'cfg=json&date=2026-05-23&i=1',          # not Israel
    'cfg=json&start=1984-08-01&end=1984-12-01',   # triennial goes by the start
    'cfg=json&start=1984-09-27&end=1984-12-01',
    'cfg=json&date=0001-01-06',
    'cfg=json&date=1752-09-09',
    'cfg=json&date=9999-12-31',
]


def fetch(base, path):
    try:
        with urllib.request.urlopen(base + path, timeout=60) as r:
            return r.status, normalize(r.read().decode())
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read()).get('error')


def paths(first, last, step):
    for q in CASES:
        yield '/leyning?' + q
    for y in range(first, last + 1, step):
        for (a, b), il in itertools.product([('01-01', '06-29'), ('06-30', '12-26'), ('12-27', '12-31')], ['off', 'on']):
            yield f'/leyning?cfg=json&start={y:04}-{a}&end={y:04}-{b}&i={il}'


def first_difference(a, b):
    i = next((i for i, (x, y) in enumerate(zip(a, b)) if x != y), min(len(a), len(b)))
    return i


def main():
    args = [int(a) for a in sys.argv[1:]]
    first, last, step = (args + [1980, 2060, 1][len(args):])[:3]
    todo = list(paths(first, last, step))
    items = differ = 0

    def one(ip):
        i, path = ip
        return path, fetch(GO, path), fetch(NODE[i % len(NODE)], path)
    with ThreadPoolExecutor(J) as ex:
        for path, go, node in ex.map(one, enumerate(todo)):
            if go[0] == 200:
                items += go[1].count('"hdate":')
            if go == node:
                continue
            differ += 1
            if differ <= int(os.environ.get('SHOW', '10')):
                print(path, go[0], node[0])
                a, b = str(go[1]), str(node[1])
                i = first_difference(a, b)
                at = max(a.rfind('"date":', 0, i), 0)
                print('  item', a[at:at + 60])
                print('  go  ', a[max(i - 60, 0):i + 160])
                print('  node', b[max(i - 60, 0):i + 160])
    print(f'{len(todo)} URLs, {items} readings, {differ} differ')
    sys.exit(1 if differ else 0)


main()
