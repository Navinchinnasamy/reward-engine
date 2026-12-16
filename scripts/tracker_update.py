#!/usr/bin/env python3
"""Update TRACKER.md: tracker_update.py T03 "✅" "note" | tracker_update.py --run "After" "Packages" "Result"."""
import sys, datetime, re
p = __file__.rsplit('/scripts/', 1)[0] + '/TRACKER.md'
s = open(p).read()
if sys.argv[1] == '--run':
    ts = datetime.datetime.now(datetime.UTC).strftime('%Y-%m-%d %H:%M')
    s = s.rstrip('\n') + f"\n| {ts} | {sys.argv[2]} | {sys.argv[3]} | {sys.argv[4]} |\n"
else:
    tid, status = sys.argv[1], sys.argv[2]
    note = sys.argv[3] if len(sys.argv) > 3 else None
    out = []
    for line in s.split('\n'):
        if line.startswith(f'| {tid} |'):
            cells = line.split('|')
            cells[4] = f' {status} '
            if note is not None:
                cells[5] = f' {note} '
            line = '|'.join(cells)
        out.append(line)
    s = '\n'.join(out)
open(p, 'w').write(s)
