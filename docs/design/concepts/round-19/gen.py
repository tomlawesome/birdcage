#!/usr/bin/env python3
"""Round 19: the dashboard finished (#168). The ratified shell (ADR-0004, round 6 M)
and canary page (round 7 O) are carried forward verbatim; this round decides what
happens round them: a window smaller than the 1600x1000 canvas, the empty install,
the navigation entries whose pages do not exist, the inert pills, and the names.
Generates direction-ao-scale-full-cage.html and direction-ap-reflow-pruned.html.
Run here: python3 gen.py"""
from datetime import date, timedelta

# ---------------------------------------------------------------- data story (rounds 1-7, extended)
NOW = 22*3600 + 4*60 + 31
QUIET_DAY, NIGHT_DAY, FIRST_DAY = date(2026, 9, 5), date(2026, 9, 12), date(2026, 8, 10)
lane = {'lan': 'var(--lan)', 'srv': 'var(--srv)', 'iot': 'var(--iot)', 'guest': 'var(--guest)'}
kind = {'sw': 'var(--sweep)', 'rp': 'var(--repeat)', 'in': 'var(--inside)', 'tc': 'var(--touch)'}
beat_off = {'lan': 9, 'srv': 41, 'iot': 22, 'guest': 3}
repeat = [321 + d*86400 + k*1200 for d in range(6) for k in range(37)][:221]
ports = {'lan': 'ssh 22 · http 80 · smb 445', 'srv': 'ssh 22 · mysql 3306 · ftp 21', 'iot': 'telnet 23 · ssh 22 · smb 445', 'guest': 'telnet 23 · ssh 22 · http 80'}
VERSION = 'birdcage 0.2.0 · ghcr.io/tomlawesome/birdcage@sha256:d288c644…'

NIGHT_HITS = {
    'lan': [('sw', [531, 532], 'root / root · session libssh2', '203.0.113.42 → canary-lan · 21:55'),
            ('in', [10389, 10407], '/ then /admin', '192.0.2.23 → canary-lan :80 · 19:11')],
    'srv': [('sw', [429, 453], 'mysql root / (empty) · root / password', '203.0.113.42 → canary-srv · 21:56'),
            ('tc', [153951], 'anonymous ftp, once', '192.0.2.88 → canary-srv :21 · yesterday 03:18')],
    'iot': [('sw', [164], 'root / toor', '203.0.113.42 → canary-iot · 22:01'),
            ('rp', repeat, '37 knocks tonight, every 20 min · six nights', '198.51.100.7 → canary-iot :445')],
    'guest': [('sw', [0, 29], 'root / 123456 · admin / admin', '203.0.113.42 → canary-guest · 22:04')],
}

# ---------------------------------------------------------------- axis (round 6; the right edge is a parameter now)
X0 = 190
G = {}


def set_width(x1):
    G['X1'] = x1
    G['SC'] = (x1 - X0) / 880


set_width(1520)
SEGS = [(0, 900, 300), (900, 3600, 180), (3600, 86400, 200), (86400, 1209600, 200)]


def cx(ago):
    x = G['X1']
    for a0, a1, w in SEGS:
        if ago <= a1:
            return x - (ago-a0)/(a1-a0)*w*G['SC']
        x -= w*G['SC']
    return X0


def axis(y, day, now_lab='NOW · 22:04:31'):
    X1 = G['X1']
    out = []
    for lab, ago in [('14 d', 1209600), ('24 h', 86400), ('1 h', 3600), ('15 m', 900)]:
        x = cx(ago)
        out.append(f'<text x="{x:.1f}" y="{y}" class="ax">{lab}</text><line x1="{x:.1f}" y1="{y-16}" x2="{x:.1f}" y2="{y-10}" class="axt"/>')
    out.append(f'<text x="{X1}" y="{y}" class="ax now" text-anchor="end">{now_lab}</text>')
    for k in range(14):
        x = cx(NOW + k*86400)
        out.append(f'<line x1="{x:.1f}" y1="{y-14}" x2="{x:.1f}" y2="{y-10}" class="axt" opacity=".6"/>')
        if k in (4, 8, 12):
            d = day - timedelta(days=k)
            out.append(f'<text x="{x:.1f}" y="{y+16}" class="axs">{d.strftime("%a %-d %b").lower()}</text>')
    out.append(f'<text x="{(cx(86400)+cx(3600))/2:.1f}" y="{y+16}" class="axs">23 hours, compressed</text>')
    out.append(f'<text x="{(cx(900)+X1)/2:.1f}" y="{y+16}" class="axs">the last quarter hour, stretched</text>')
    return '\n'.join(out)


# ---------------------------------------------------------------- the trace (round 6, verbatim)
BAND = [290, 302, 314, 326]


def beats(y, off, since=0):
    out, a = [], off
    while a < 900:
        if a >= since:
            out.append(f'<rect x="{cx(a)-.7:.1f}" y="{y-2}" width="1.4" height="4" fill="var(--ink-3)" opacity=".55"/>')
        a += 60
    return '\n'.join(out)


def clusters(agos, gap=6):
    xs = sorted(cx(a) for a in agos)
    out = []
    for x in xs:
        if out and x - out[-1][1] <= gap:
            out[-1][1] = x
            out[-1][2] += 1
        else:
            out.append([x, x, 1])
    return out


def bump(x0, x1, y, h, col, w=16):
    X1 = G['X1']
    a, b = x0 - w, min(x1 + w, X1)
    d = (f'M{a:.1f},{y} C{a+w*.55:.1f},{y} {x0-w*.45:.1f},{y-h} {x0:.1f},{y-h} '
         f'L{x1:.1f},{y-h} C{x1+(b-x1)*.45:.1f},{y-h} {b-(b-x1)*.55:.1f},{y} {b:.1f},{y}')
    return (f'<path d="{d}" fill="{col}" fill-opacity=".14" stroke="none"/>'
            f'<path d="{d}" fill="none" stroke="{col}" stroke-width="1.5" stroke-linejoin="round"/>')


CH, LH = 6.4, 28


def label_box(x, l1, l2):
    X1 = G['X1']
    w = max(len(l1)+2, len(l2)*.9)*CH
    if x + w/2 > X1:
        return 'end', X1, X1-w, X1
    if x - w/2 < X0:
        return 'start', X0, X0, X0+w
    return 'middle', x, x-w/2, x+w/2


def label(anchor, xx, y, col, l1, l2):
    return (f'<text x="{xx:.1f}" y="{y-16}" class="bl" text-anchor="{anchor}"><tspan fill="{col}">✱ </tspan>{l1}</text>'
            f'<text x="{xx:.1f}" y="{y-4}" class="bl dim" text-anchor="{anchor}">{l2}</text>')


def trace(hits=None):
    X1 = G['X1']
    parts, rises = [], []
    hits = hits or {}
    for y, c in zip(BAND, lane):
        parts.append(f'<line x1="{X0}" y1="{y}" x2="{X1}" y2="{y}" stroke="{lane[c]}" stroke-width="1.2" opacity=".6"/>')
        parts.append(beats(y, beat_off[c]))
        parts.append(f'<text x="{X0-10}" y="{y+3}" class="bandlab" fill="{lane[c]}" text-anchor="end">canary-{c}</text>')
        for k, agos, l1, l2 in hits.get(c, []):
            cl = clusters(agos)
            widest = max(range(len(cl)), key=lambda i: (cl[i][1]-cl[i][0], cl[i][2]))
            for i, (xa, xb, n) in enumerate(cl):
                rises.append([xa, xb, y, k, l1, l2, i == widest])
    rises.sort(key=lambda r: r[0])
    placed = []
    for r in rises:
        xa, xb, y, k, l1, l2, lab = r
        if not lab:
            parts.append(bump(xa, xb, y, 16, kind[k], 12))
            continue
        w = max(len(l1)+2, len(l2)*.9)*CH
        h = 34
        while True:
            bw = 14 + h*.2
            mid = (xa+xb)/2
            cands = [('end', xa-bw-6)] if mid > X1-300 else [label_box(mid, l1, l2)[:2], ('end', xa-bw-6), ('start', min(xb, X1)+bw+6)]
            free = None
            for anchor, ax in cands:
                bx0, bx1 = (ax-w, ax) if anchor == 'end' else (ax, ax+w) if anchor == 'start' else (ax-w/2, ax+w/2)
                if bx0 < X0-140 or bx1 > X1:
                    continue
                if not any(bx0 < px1+8 and bx1 > px0-8 and (y-h-LH) < pb+6 and (y-h) > pt-6 for px0, px1, pt, pb in placed):
                    free = (anchor, ax, bx0, bx1)
                    break
            if free:
                anchor, ax, bx0, bx1 = free
                break
            h += 30
        placed.append((bx0, bx1, y-h-LH, y-h))
        placed.append((xa-bw, min(xb+bw, X1), y-h, y))
        parts.append(bump(xa, xb, y, h, kind[k], bw))
        parts.append(label(anchor, ax, y-h, kind[k], l1, l2))
    top = min([BAND[0]-60] + [pt-10 for _, _, pt, _ in placed])
    parts.append(f'<line x1="{X1}" y1="{top:.0f}" x2="{X1}" y2="{BAND[-1]+40}" class="brink"/>')
    return parts, top


# ---------------------------------------------------------------- the line, alone (round 7, verbatim)
Y = 300
SELFTEST_AGO = NOW - 4*3600


def selftest_ticks(mode):
    out = []
    for k in range(14):
        ago = SELFTEST_AGO + k*86400
        x = cx(ago)
        if mode == 'failed' and k == 0:
            out.append(f'<circle cx="{x:.1f}" cy="{Y+10}" r="3.4" fill="var(--ink)" stroke="var(--ink)" stroke-width="1.2"/>')
            out.append(f'<line x1="{x:.1f}" y1="{Y+6}" x2="{x:.1f}" y2="{Y-34}" stroke="var(--ink-3)" stroke-width="1"/>')
            out.append(f'<text x="{x:.1f}" y="{Y-52}" class="bl" text-anchor="middle">self-test 04:00 · <tspan fill="var(--ink)" font-weight="700">telnet did not answer</tspan></text>')
            out.append(f'<text x="{x:.1f}" y="{Y-40}" class="bl dim" text-anchor="middle">ssh, smb, portscan answered · next run 04:00 tomorrow</text>')
        else:
            out.append(f'<circle cx="{x:.1f}" cy="{Y+10}" r="2.8" fill="var(--void)" stroke="var(--ink-3)" stroke-width="1.1"/>')
    return '\n'.join(out)


def silences():
    out = []
    for a0, lab, dy in [(4*86400 - 6*60, 'tue 1 sep · silent 11 min', -26), (2*86400 + NOW - (7*3600+12*60), 'thu 3 sep · silent 1 min', -12)]:
        x = cx(a0)
        out.append(f'<circle cx="{x:.1f}" cy="{Y}" r="3.2" fill="var(--void)" stroke="var(--ink-3)" stroke-width="1.2"/>')
        out.append(f'<text x="{x-8:.1f}" y="{Y+dy}" class="bl dim" text-anchor="end">{lab}</text>')
    return ''.join(out)


def line_alone(mode='failed'):
    X1 = G['X1']
    col = lane['iot']
    parts = [f'<line x1="{X0}" y1="{Y}" x2="{X1}" y2="{Y}" stroke="{col}" stroke-width="1.6" opacity=".7"/>', beats(Y, beat_off['iot']), silences(),
             f'<text x="{X0-10}" y="{Y+3}" class="bandlab" fill="{col}" text-anchor="end">canary-iot</text>', selftest_ticks(mode),
             f'<line x1="{X1}" y1="{Y-110}" x2="{X1}" y2="{Y+40}" class="brink"/>']
    return parts


# ---------------------------------------------------------------- chrome
CSS = """
  :root {
    --void: #06080e; --raised: #0f1422;
    --hair: rgba(160,185,230,.13); --hair-2: rgba(160,185,230,.26);
    --ink: #e9eefb; --ink-2: #97a4c4; --ink-3: #55628a; --accent: #9db8e8;
    --lan: #3987e5; --srv: #199e70; --iot: #c98500; --guest: #d76a9e;
    --ok: #37b364; --alarm: #ff5470; --now: #e8b05a;
    --sweep: #ff5470; --repeat: #ff9e64; --inside: #f072c8; --touch: #b8c56a;
    --sans: system-ui, -apple-system, "Segoe UI", sans-serif;
    --mono: ui-monospace, "SF Mono", Menlo, Consolas, monospace;
  }
  * { box-sizing: border-box; }
  html, body { margin: 0; }
  body { background: var(--void); color: var(--ink); font: 13.5px/1.5 var(--sans); -webkit-font-smoothing: antialiased; }
  .scene { position: relative; width: 1600px; height: 1000px; margin: 0 auto 40px; overflow: hidden;
    background: radial-gradient(1100px 600px at 75% -15%, rgba(80,115,205,.07), transparent 60%), var(--void); border-bottom: 1px solid var(--hair-2); }
  .page { position: absolute; inset: 0; }
  .tag { position: absolute; left: 50%; transform: translateX(-50%); bottom: 0; white-space: nowrap; font: 9.5px var(--mono); letter-spacing: .12em; color: var(--ink-3); z-index: 9; }
  .wordmark { position: absolute; top: 18px; left: 24px; font-weight: 800; font-size: 15px; letter-spacing: .04em; }
  .wordmark em { font-style: normal; color: var(--accent); }
  .tabs { position: absolute; top: 21px; left: 150px; display: flex; gap: 20px; font: 12px var(--sans); color: var(--ink-3); }
  .tabs .on { color: var(--ink); position: relative; }
  .tabs .on::after { content: ''; position: absolute; left: 0; right: 0; bottom: -4px; height: 1px; background: var(--accent); }
  .tabs .crumb { color: var(--ink-3); } .tabs .crumb b { color: var(--iot); font: 700 12px var(--mono); }
  .status { position: absolute; top: 20px; right: 40px; display: flex; gap: 16px; align-items: center; font: 11px var(--mono); color: var(--ink-2); }
  .status .dot { display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: var(--ok); margin-right: 5px; vertical-align: 1px; }
  .status .dot.off { background: none; border: 1.5px solid var(--ink-2); animation: none; }
  .status .flag { color: var(--alarm); } .status .flag b { color: var(--void); background: var(--alarm); border-radius: 9px; padding: 0 7px; font-weight: 700; font-size: 10.5px; }
  .status .mute { color: var(--ink); font-weight: 700; }
  .status .who { color: var(--ink-3); border: 1px solid var(--hair-2); border-radius: 999px; padding: 2px 10px; }
  .ranges { display: flex; gap: 4px; margin-right: 8px; } .ranges span { font: 11px var(--mono); color: var(--ink-3); padding: 2px 9px; border-radius: 4px; }
  .ranges .on { color: var(--ink); background: var(--raised); border: 1px solid var(--hair-2); }
  .deck { position: absolute; right: 8px; top: 50%; transform: translateY(-50%); display: flex; flex-direction: column; gap: 30px; align-items: center; }
  .deck span { writing-mode: sideways-lr; color: var(--ink-3); font: 500 9.5px var(--mono); letter-spacing: .22em; }
  .deck .on { color: var(--ink); font-size: 12px; letter-spacing: .26em; }
  .deck .k-lan { color: var(--lan); } .deck .k-srv { color: var(--srv); } .deck .k-iot { color: var(--iot); } .deck .k-guest { color: var(--guest); }
  .deck .k-lan, .deck .k-srv, .deck .k-iot, .deck .k-guest { opacity: .55; }
  .ibtn { position: absolute; left: 14px; bottom: 12px; width: 18px; height: 18px; border-radius: 50%; border: 1px solid var(--hair-2); color: var(--ink-3); font: italic 600 11px Georgia, serif; text-align: center; line-height: 16px; }

  .score { position: absolute; inset: 0; pointer-events: none; }
  .ax { font: 600 9.5px var(--mono); letter-spacing: .12em; fill: var(--ink-3); text-transform: uppercase; }
  .ax.now { fill: var(--now); letter-spacing: .06em; }
  .axs { font: 9px var(--sans); fill: var(--ink-3); text-anchor: middle; opacity: .8; }
  .axt { stroke: var(--hair-2); }
  .brink { stroke: var(--now); stroke-width: 1.6; }
  .bandlab { font: 600 9.5px var(--mono); }
  .bl { font: 10.5px var(--mono); fill: var(--ink); } .bl.dim { fill: var(--ink-3); font-size: 9.5px; }
  .bl.it { font: italic 11px var(--sans); fill: var(--ink-3); }

  .grp { position: absolute; left: 54px; font: 600 9.5px var(--mono); letter-spacing: .16em; color: var(--ink-3); text-transform: uppercase; }
  .grp b { color: var(--ink-2); font-weight: 600; } .grp .r { color: var(--alarm); } .grp .c { color: var(--iot); }
  .hero { position: absolute; left: 54px; font: 500 26px/1.2 var(--sans); color: var(--ink); letter-spacing: -.01em; }
  .hero b { font-weight: 700; } .hero .ok { color: var(--ok); } .hero .r { color: var(--alarm); } .hero .c { color: var(--iot); }
  .sub { position: absolute; left: 54px; width: 900px; font: 13px/1.55 var(--sans); color: var(--ink-2); }
  .sub b { color: var(--ink); font-weight: 600; } .sub .ip, .ip { font: 12.5px var(--mono); color: var(--ink); }
  .quiet-line { position: absolute; left: 54px; font: italic 13px/1.5 var(--sans); color: var(--ink-3); }
  .acts { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .pill { font: 600 11px var(--sans); color: var(--accent); border: 1px solid var(--hair-2); border-radius: 999px; padding: 3px 12px; white-space: nowrap; }
  .pill.quiet { color: var(--ink-3); } .pill.open { color: var(--ink); background: var(--raised); }
  code, .cmd { font: 12px var(--mono); color: var(--ink); }

  /* the canary tiles (round 6 M) */
  .tiles { position: absolute; left: 54px; right: 80px; display: grid; grid-template-columns: repeat(4, 1fr); gap: 18px; }
  .tile { --c: var(--ink-2); position: relative; padding: 14px 16px 12px; background: var(--raised); border: 1px solid var(--c); border-radius: 8px; }
  .tile.silent { border-color: var(--ink-3); border-style: dashed; background: transparent; }
  .tile .n { font: 700 12.5px var(--mono); color: var(--c); }
  .tile .n small { font-weight: 500; color: var(--ink-3); margin-left: 8px; }
  .tile .st { margin-top: 6px; padding-right: 96px; font: 11px var(--mono); color: var(--ink-2); }
  .tile .st .ok { color: var(--ok); } .tile .st .al { color: var(--alarm); font-weight: 700; } .tile .st .rp { color: var(--repeat); font-weight: 700; }
  .tile .pt { margin-top: 8px; font: 10px var(--mono); color: var(--ink-3); }
  .tile .big { position: absolute; right: 16px; top: 12px; font: 600 20px var(--sans); color: var(--ink); letter-spacing: -.02em; }
  .tile .big small { display: block; font: 9px var(--mono); color: var(--ink-3); letter-spacing: .12em; text-transform: uppercase; text-align: right; font-weight: 600; }
  .tile.k-lan { --c: var(--lan); } .tile.k-srv { --c: var(--srv); } .tile.k-iot { --c: var(--iot); } .tile.k-guest { --c: var(--guest); }

  /* the state history (#56, as built) */
  .hist { position: absolute; left: 54px; right: 80px; }
  .hist .hrow { display: grid; grid-template-columns: 110px 1fr 220px; column-gap: 14px; align-items: center; height: 22px; }
  .hist .who { font: 600 10.5px var(--mono); } .hist .bar { position: relative; height: 6px; border-radius: 3px; background: var(--hair); overflow: hidden; }
  .hist .sp { position: absolute; top: 0; bottom: 0; background: var(--ok); opacity: .45; } .hist .sp.sw { background: var(--sweep); opacity: .9; } .hist .sp.off { background: var(--ink-3); opacity: .9; }
  .hist .sum { font: 10.5px var(--mono); color: var(--ink-3); }

  /* the events (round 6) */
  .row { position: absolute; left: 40px; right: 80px; height: 70px; display: grid; grid-template-columns: 92px 132px 1fr auto; column-gap: 16px; align-items: center; padding-left: 14px; border-bottom: 1px solid var(--hair); }
  .row::before { content: ''; position: absolute; left: 0; top: 10px; bottom: 10px; width: 3px; border-radius: 2px; background: var(--k); }
  .row.k-sw { --k: var(--sweep); } .row.k-rp { --k: var(--repeat); } .row.k-in { --k: var(--inside); } .row.k-tc { --k: var(--touch); } .row.k-off { --k: var(--ink-2); }
  .row .t { font: 11px var(--mono); color: var(--ink); } .row .t small { display: block; font: 10px var(--mono); color: var(--ink-3); }
  .row .kind { font: 700 11px var(--mono); letter-spacing: .06em; color: var(--k); white-space: nowrap; }
  .row .kind small { display: block; font: 10px var(--mono); color: var(--ink-3); letter-spacing: 0; margin-top: 3px; font-weight: 500; }
  .row .who { font: 12.5px var(--sans); color: var(--ink-2); line-height: 1.45; }
  .row .who .ip { font: 12.5px var(--mono); color: var(--ink); } .row .who b { color: var(--ink); font-weight: 600; }
  .row .who i { display: inline-block; width: 7px; height: 7px; border-radius: 50%; margin: 0 1px 0 3px; vertical-align: 0; }
  /* raw lines: the row opens in place, one mono line per hit (#168 call 4) */
  .raw { position: absolute; left: 54px; right: 80px; padding: 10px 0 10px 146px; border-bottom: 1px solid var(--hair); font: 11px/1.7 var(--mono); color: var(--ink-2); }
  .raw .l { display: grid; grid-template-columns: 92px 110px 90px 1fr; column-gap: 16px; } .raw .l b { color: var(--ink); font-weight: 600; } .raw .l .g { color: var(--ink-3); }
  .raw .l .c-lan { color: var(--lan); } .raw .l .c-srv { color: var(--srv); } .raw .l .c-iot { color: var(--iot); } .raw .l .c-guest { color: var(--guest); }
  .raw .more { color: var(--ink-3); font-style: italic; font-family: var(--sans); margin-top: 4px; }

  .legend { position: absolute; left: 54px; right: 80px; font: 11px var(--sans); color: var(--ink-3); display: flex; gap: 22px; flex-wrap: wrap; }
  .legend i { display: inline-block; width: 8px; height: 8px; border-radius: 50%; vertical-align: -1px; margin-right: 5px; }
  .legend .ln { display: inline-block; width: 22px; height: 0; border-top: 1.5px solid var(--lan); vertical-align: 3px; margin-right: 6px; opacity: .7; }
  .legend .gap { display: inline-block; width: 22px; height: 0; border-top: 1.5px dashed var(--ink-3); vertical-align: 3px; margin-right: 6px; }
  .legend .tick { display: inline-block; width: 6px; height: 6px; border-radius: 50%; border: 1px solid var(--ink-3); vertical-align: -1px; margin-right: 6px; }
  .legend .nw { color: var(--now); }
  .foot { position: absolute; left: 0; right: 40px; bottom: 14px; display: flex; justify-content: center; gap: 60px; font: 12.5px var(--sans); color: var(--ink-2); }
  .foot b { color: var(--ink); font-weight: 600; } .foot .r { color: var(--alarm); } .foot .ok { color: var(--ok); font-weight: 600; }

  /* the canary page's lower half (round 7 O) */
  .col { position: absolute; }
  .col h3 { margin: 0 0 10px; font: 600 9.5px var(--mono); letter-spacing: .16em; color: var(--ink-3); text-transform: uppercase; }
  .col h3 b { color: var(--ink-2); font-weight: 600; } .col h3 .ok { color: var(--ok); } .col h3 .r { color: var(--ink); }
  .facts { display: grid; grid-template-columns: 110px 1fr; row-gap: 6px; column-gap: 12px; font: 11.5px var(--mono); color: var(--ink); }
  .facts span:nth-child(odd) { color: var(--ink-3); } .facts .c { color: var(--iot); } .facts .ok { color: var(--ok); } .facts .host { color: var(--ink-3); font-size: 10.5px; }
  .strip { display: flex; gap: 12px; }
  .svc { --b: var(--ok); width: 176px; padding: 10px 12px 9px; border: 1px solid var(--b); border-radius: 8px; background: var(--raised); }
  .svc .n { font: 700 12px var(--mono); color: var(--ink); } .svc .n small { color: var(--ink-3); font-weight: 500; margin-left: 6px; }
  .svc .r { margin-top: 4px; font: 11px var(--mono); color: var(--b); }
  .svc .g { margin-top: 6px; font: 600 9px var(--mono); letter-spacing: .14em; text-transform: uppercase; color: var(--ink-3); }
  .svc.no { --b: var(--ink); background: transparent; } .svc.no .r { font-weight: 700; }
  .svc.un { --b: var(--ink-3); border-style: dashed; background: transparent; } .svc.un .r { color: var(--ink-3); }
  .strip-note { margin-top: 10px; font: italic 12px/1.5 var(--sans); color: var(--ink-3); }
  .thread { position: relative; padding-left: 26px; }
  .thread::before { content: ''; position: absolute; left: 6px; top: 6px; bottom: 6px; width: 0; border-left: 1px solid var(--hair-2); }
  .thread .ev { position: relative; margin: 0 0 9px; font: 12.5px/1.45 var(--sans); color: var(--ink-2); }
  .thread .ev::before { content: ''; position: absolute; left: -24px; top: 6px; width: 7px; height: 7px; border-radius: 50%; background: var(--void); border: 1.4px solid var(--ink-3); }
  .thread .ev.ok::before { border-color: var(--ok); background: var(--ok); }
  .thread .ev.fault::before { border-color: var(--ink); background: var(--ink); }
  .thread .ev.live::before { border-color: var(--ink); background: var(--void); border-width: 2px; }
  .thread .ev .t { font: 11px var(--mono); color: var(--ink-3); display: inline-block; width: 120px; }
  .thread .ev .a { font: 600 11px var(--mono); color: var(--ink-2); display: inline-block; width: 86px; }
  .thread .ev b { color: var(--ink); font-weight: 600; } .thread .ev .dur { color: var(--ink-3); font: 11px var(--mono); }
  .thread .more { color: var(--ink-3); font-style: italic; font-size: 12px; }

  /* the empty install (#168 call 2) */
  .steps { position: absolute; left: 54px; width: 980px; display: grid; grid-template-columns: 26px 1fr; row-gap: 14px; column-gap: 12px; font: 13px/1.5 var(--sans); color: var(--ink-2); }
  .steps .k { font: 600 11px var(--mono); color: var(--ink-3); letter-spacing: .1em; padding-top: 3px; }
  .steps b { color: var(--ink); font-weight: 600; }
  .steps code { display: inline-block; margin-top: 3px; padding: 3px 9px; border: 1px solid var(--hair-2); border-radius: 5px; background: var(--raised); }
  .steps .why { display: block; font-size: 12px; color: var(--ink-3); margin-top: 2px; }
  .emptyline { position: absolute; left: 54px; font: italic 13px/1.5 var(--sans); color: var(--ink-3); }

  /* the small window (#168 call 1) */
  .scene.win { width: 1280px; height: 800px; }
  .scene.win .zoom { position: absolute; left: 0; top: 0; width: 1600px; height: 1000px; transform: scale(.8); transform-origin: 0 0; }
  .scene.win .tag { bottom: auto; top: 0; }
  .winlab { position: absolute; left: 44px; bottom: 8px; font: 9.5px var(--mono); letter-spacing: .12em; color: var(--ink-3); z-index: 9; }
  .scene.flow { width: 1280px; height: auto; min-height: 800px; padding: 0 0 48px; }
  .flow .fold { position: absolute; left: 0; right: 0; top: 800px; height: 0; border-top: 1px dashed var(--hair-2); z-index: 30; }
  .flow .fold span { position: absolute; left: 16px; bottom: 6px; writing-mode: sideways-lr; font: 9.5px var(--mono); letter-spacing: .12em; color: var(--ink-3); white-space: nowrap; }
  .flow .main { padding: 70px 80px 0 54px; }
  .flow .grp, .flow .hero, .flow .sub, .flow .tiles, .flow .hist, .flow .row, .flow .raw, .flow .legend, .flow .foot, .flow .quiet-line, .flow .col { position: static; }
  .flow .hero { margin-top: 10px; } .flow .sub { margin-top: 8px; width: auto; max-width: 900px; }
  .flow svg.band { display: block; width: 100%; height: auto; margin-top: 6px; }
  .flow .tiles { grid-template-columns: repeat(2, 1fr); margin-top: 14px; }
  .flow .hist { margin-top: 26px; } .flow .hist .grp, .flow .ev-h { margin-bottom: 8px; }
  .flow .ev-h { margin-top: 26px; } .flow .quiet-line { margin-top: 6px; }
  .flow .row { height: 70px; margin-left: -14px; } .flow .raw { padding-left: 132px; }
  .flow .legend { margin-top: 26px; } .flow .foot { margin-top: 22px; justify-content: center; }
  .flow .deck { top: 400px; }
  .flow .two { display: grid; grid-template-columns: 1fr 380px; column-gap: 40px; margin-top: 30px; align-items: start; }
  .flow .strip { flex-wrap: wrap; } .flow .col h3 { margin-top: 0; }

  /* the about sheet (#168 call 4, the i button) */
  .dim { position: absolute; inset: 0; background: rgba(6,8,14,.72); z-index: 20; }
  .sheet { position: absolute; left: 54px; bottom: 110px; width: 640px; padding: 22px 26px 20px; background: var(--raised); border: 1px solid var(--hair-2); border-radius: 10px; z-index: 21; font: 13px/1.55 var(--sans); color: var(--ink-2); }
  .sheet h2 { margin: 0 0 2px; font: 800 15px var(--sans); color: var(--ink); letter-spacing: .04em; } .sheet h2 em { font-style: normal; color: var(--accent); }
  .sheet .v { font: 11px var(--mono); color: var(--ink-3); margin-bottom: 14px; }
  .sheet h3 { margin: 14px 0 4px; font: 600 9.5px var(--mono); letter-spacing: .16em; color: var(--ink-3); text-transform: uppercase; }
  .sheet p { margin: 0 0 6px; } .sheet b { color: var(--ink); font-weight: 600; } .sheet code { font-size: 11.5px; }
  .sheet .x { position: absolute; right: 14px; top: 12px; font: 11px var(--mono); color: var(--ink-3); }

  @media (prefers-reduced-motion: no-preference) { .status .dot { animation: pulse 1.8s ease-in-out infinite; } .status .dot.off { animation: none; } @keyframes pulse { 50% { opacity: .4; } } }
"""

TABS_FULL = ['the cage', 'visitors', 'audit log', 'settings']
DECK_FULL = ['THE CAGE', 'VISITORS', 'AUDIT LOG', 'SETTINGS']
STATUS = {
    'empty': '<span><span class="dot off"></span>NOTHING ENROLLED</span><span>0 visitors</span>',
    'quiet': '<span><span class="dot"></span>QUIET · 4 of 4 phoning home</span><span>0 visitors · 14 d</span>',
    'failed': '<span><span class="dot"></span>4 of 4 phoning home · <span class="mute">canary-iot failed its self-test</span></span><span>0 visitors · 14 d</span>',
    'night': '<span><span class="dot"></span>LIVE · 4 canaries</span><span class="flag">⚑ <b>1</b></span><span>4 visitors</span>',
}
LEGEND_CAGE = ('<span><span class="ln"></span>a line is a canary\'s heartbeat, unbroken</span><span><span class="gap"></span>a drop is silence</span>'
               '<span>a rise is a visitor, its words at the top, by kind: <i style="background:var(--sweep)"></i>sweep <i style="background:var(--repeat)"></i>repeat '
               '<i style="background:var(--inside)"></i>from inside <i style="background:var(--touch)"></i>one touch</span>'
               '<span>dim marks are single heartbeats where the axis is stretched</span><span class="nw">— the brink · now</span>')
LEGEND_IOT = ('<span><span class="ln" style="border-color:var(--iot)"></span>the line is this canary\'s heartbeat, unbroken</span><span><span class="gap"></span>a drop is silence</span>'
              '<span><span class="tick"></span>a hollow tick under the line is birdcage testing its own canary, 04:00 daily</span>'
              '<span>a rise is a visitor: <i style="background:var(--sweep)"></i>sweep <i style="background:var(--repeat)"></i>repeat '
              '<i style="background:var(--inside)"></i>from inside <i style="background:var(--touch)"></i>one touch</span><span class="nw">— the brink · now</span>')


def chrome(status, pruned, tab=0, crumb='', canaries=('lan', 'srv', 'iot', 'guest'), range_on='14 d'):
    """AO: four tabs and the same four words on the deck. AP: no tab row; the deck lists what exists -- the cage and its canaries."""
    rng = ''.join(f'<span{" class=on" if r == range_on else ""}>{r}</span>' for r in ['15 m', '1 h', '24 h', '14 d', '90 d'])
    if pruned:
        tb = ''
        items = ['<span class="on">THE CAGE</span>' if not crumb else '<span>THE CAGE</span>'] + \
                [f'<span class="k-{c}{" on" if crumb == c else ""}">canary-{c}</span>' for c in canaries]
        dk = ''.join(items)
    else:
        tb = ''
        for i, t in enumerate(TABS_FULL):
            tb += f'<span{" class=on" if i == tab else ""}>{t}</span>'
            if i == 0 and crumb:
                tb += f'<span class="crumb">› <b>canary-{crumb}</b></span>'
        tb = f'  <div class="tabs">{tb}</div>\n'
        dk = ''.join(f'<span{" class=on" if i == tab else ""}>{d}</span>' for i, d in enumerate(DECK_FULL))
    return (f'  <div class="wordmark">BIRD<em>CAGE</em></div>\n{tb}'
            f'  <div class="status"><div class="ranges">{rng}</div>{STATUS[status]}<span class="who">avery (admin)</span></div>\n'
            f'  <div class="deck">{dk}</div>\n')


def page(title, scenes):
    return (f'<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n<meta name="viewport" content="width=device-width, initial-scale=1">\n'
            f'<title>{title}</title>\n<style>{CSS}</style>\n</head>\n<body>\n\n' + '\n\n'.join(scenes) + '\n\n</body>\n</html>\n')


def scene(sid, aria, body, tag, cls=''):
    return f'<section class="scene {cls}" id="{sid}" aria-label="{aria}">\n{body}  <div class="ibtn" aria-label="about birdcage">i</div>\n  <div class="tag">{tag}</div>\n</section>'


def svg(parts, w=1600, h=1000):
    return f'  <svg class="score" viewBox="0 0 {w} {h}" aria-hidden="true">\n' + '\n'.join(p for p in parts if p) + '\n  </svg>\n'


# ---------------------------------------------------------------- the cage, the sweep night (round 6, with this round's fixes)
NIGHT_SUB = ('<span class="ip">203.0.113.42</span> has reached <b>all four canaries in nine minutes</b> — ssh, then mysql, default passwords — '
             'and is still arriving. Three more visitors in the fortnight.')
TILE_TOP, ROWS_TOP, ROW_H = 430, 604, 70


def tile(c, st, big, big_lab, acts='', cls=''):
    return (f'    <div class="tile k-{c} {cls}"><div class="n">canary-{c}<small>on {c}</small></div><div class="st">{st}</div>'
            f'<div class="pt">{ports[c]}</div><div class="big">{big}<small>{big_lab}</small></div>{acts}</div>\n')


def night_tiles(top=None):
    out = f'  <div class="tiles"{"" if top is None else f" style=top:{top}px"}>\n'
    st = {'lan': '<span class="ok">● 9 s</span> · <span class="al">✱ swept 21:55</span><br>from inside 19:11',
          'srv': '<span class="ok">● 41 s</span> · <span class="al">✱ swept 21:56</span><br>one touch yesterday',
          'iot': '<span class="ok">● 22 s</span> · <span class="al">✱ swept 22:01</span> · <span class="rp">repeat :445</span>',
          'guest': '<span class="ok">● 3 s</span> · <span class="al">✱ swept 22:04</span>'}
    big = {'lan': '4', 'srv': '3', 'iot': '222', 'guest': '2'}
    for c in lane:
        out += tile(c, st[c], big[c], 'hits · 14 d')
    return out + '  </div>\n'


def dots(cs):
    return ''.join(f'<i style="background:{lane[c]}"></i>' for c in cs)


# one row per visitor; the pills are only the ones that do something (call 4): raw lines opens in place,
# the mikroview pills stay behind their flag, "already blocked" is a statement, not a button.
EVENTS_NIGHT = [
    ('k-sw', '22:04:31<small>9 m · still arriving</small>', '✱ SWEEP<small>7× · 4 of 4</small>',
     f'<span class="ip">203.0.113.42</span> walked <b>all four canaries</b> {dots(["guest","iot","srv","lan"])} in nine minutes — ssh, then mysql, default passwords. Never seen before tonight.',
     '<span class="pill open">raw lines ▾</span>'),
    ('k-rp', '21:59:10<small>6 nights · on schedule</small>', '✱ REPEAT<small>221× · 1 of 4</small>',
     f'<span class="ip">198.51.100.7</span> knocks on <b>canary-iot :445</b> {dots(["iot"])} every ~20 minutes through the night, six nights running. Community-blocked since Tuesday.',
     '<span class="pill">raw lines ▸</span><span class="pill quiet">already blocked</span>'),
    ('k-in', '19:11:22<small>3 h ago</small>', '✱ FROM INSIDE<small>2× · 1 of 4</small>',
     f'<span class="ip">192.0.2.23</span>, a guest device, browsed <b>canary-lan :80</b> {dots(["lan"])} and tried /admin. Never auto-blocked (#33).',
     '<span class="pill">raw lines ▸</span>'),
    ('k-tc', 'yesterday<small>03:18:40</small>', '▲ ONE TOUCH<small>1× · 1 of 4</small>',
     f'<span class="ip">192.0.2.88</span> logged in to <b>canary-srv :21</b> {dots(["srv"])} as anonymous, once, and left.',
     '<span class="pill">raw lines ▸</span>'),
]
RAW_SWEEP = [('22:04:31', 'guest', 'ssh :22', 'admin / admin'), ('22:04:02', 'guest', 'ssh :22', 'root / 123456'),
             ('22:01:47', 'iot', 'ssh :22', 'root / toor'), ('21:56:58', 'srv', 'mysql :3306', 'root / password'),
             ('21:56:34', 'srv', 'mysql :3306', 'root / (empty)'), ('21:55:40', 'lan', 'ssh :22', 'session opened · libssh2 1.11'),
             ('21:55:39', 'lan', 'ssh :22', 'root / root')]


def raw_block(top=None, more='seven lines · every hit this address made, newest first · what the canary logged, verbatim'):
    ls = ''.join(f'<div class="l"><span>{t}</span><span class="c-{c}">canary-{c}</span><span class="g">{s}</span><b>{w}</b></div>' for t, c, s, w in RAW_SWEEP)
    return f'  <div class="raw"{"" if top is None else f" style=top:{top}px"}>{ls}<div class="more">{more}</div></div>\n'


def rows(events, top=None, raw_after=None):
    out, y = '', top
    for i, (k, t, kd, who, acts) in enumerate(events):
        style = '' if top is None else f' style="top:{y}px"'
        out += (f'  <div class="row {k}"{style}><div class="t">{t}</div><div class="kind">{kd}</div>'
                f'<div class="who">{who}</div><div class="acts">{acts}</div></div>\n')
        if top is not None:
            y += ROW_H
        if raw_after == i:
            out += raw_block(None if top is None else y)
            if top is not None:
                y += 182
    return out


def history_block(top=None):
    out = f'  <div class="hist"{"" if top is None else f" style=top:{top}px"}>\n    <div class="grp" style="position:static;margin-bottom:8px">state history · 14 days · <b>4</b> canaries</div>\n'
    for c in lane:
        sw = {'lan': 99.3, 'srv': 99.4, 'iot': 99.6, 'guest': 99.8}[c]
        extra = '<span class="sp off" style="left:30%;width:.4%"></span><span class="sp off" style="left:41%;width:.1%"></span>' if c == 'iot' else ''
        out += (f'    <div class="hrow"><span class="who" style="color:{lane[c]}">canary-{c}</span><div class="bar"><span class="sp" style="left:0;width:{sw}%"></span>'
                f'{extra}<span class="sp sw" style="left:{sw}%;width:.5%"></span></div><span class="sum">{"quiet 14 d · swept tonight" if c != "iot" else "two silences · swept tonight"}</span></div>\n')
    return out + '  </div>\n'


def cage_night_1600(pruned):
    set_width(1520)
    parts, _ = trace(NIGHT_HITS)
    parts.append(axis(BAND[-1]+42, NIGHT_DAY))
    body = chrome('night', pruned) + svg(parts)
    body += '  <div class="grp" style="top:70px">the cage · fri 12 sep · <span class="r">1 flagged</span> · 232 hits today</div>\n'
    body += '  <div class="hero" style="top:94px"><b class="r">One address is walking the cage.</b></div>\n'
    body += f'  <div class="sub" style="top:134px">{NIGHT_SUB}</div>\n'
    body += night_tiles(TILE_TOP)
    body += history_block(560)
    body += f'  <div class="grp" style="top:{ROWS_TOP+90}px">events · 14 days · <b>4 visitors</b> · newest first</div>\n' + rows(EVENTS_NIGHT[:2], ROWS_TOP+116)
    body += '  <div class="foot"><span>a quiet fortnight until <b>21:55</b> tonight — <span class="r">one address is walking the cage right now</span></span></div>\n'
    body += f'  <div class="legend" style="top:912px">{LEGEND_CAGE}</div>\n'
    return body


def cage_night_flow(pruned):
    """AP: the same page in document flow at 1280 wide. The band is redrawn at the narrower width -- the axis compresses,
    the words keep their size -- and the sections stack and scroll. The deck sits mid-window, fixed to the viewport."""
    set_width(1200)
    parts, top = trace(NIGHT_HITS)
    y0 = top - 20
    parts.append(axis(BAND[-1]+42, NIGHT_DAY))
    h = BAND[-1] + 62 - y0
    band = (f'<svg class="band" viewBox="0 {y0:.0f} 1280 {h:.0f}" aria-hidden="true">' + '\n'.join(parts) + '</svg>')
    body = chrome('night', pruned)
    body += '  <div class="main">\n'
    body += '  <div class="grp">the cage · fri 12 sep · <span class="r">1 flagged</span> · 232 hits today</div>\n'
    body += '  <div class="hero"><b class="r">One address is walking the cage.</b></div>\n'
    body += f'  <div class="sub">{NIGHT_SUB}</div>\n'
    body += band + night_tiles() + history_block()
    body += '  <div class="grp ev-h">events · 14 days · <b>4 visitors</b> · newest first</div>\n' + rows(EVENTS_NIGHT, raw_after=0)
    body += f'  <div class="legend">{LEGEND_CAGE}</div>\n'
    body += '  <div class="foot"><span>a quiet fortnight until <b>21:55</b> tonight — <span class="r">one address is walking the cage right now</span></span></div>\n'
    body += '  </div>\n  <div class="fold"><span>800 px · the window\'s bottom edge · the rest scrolls</span></div>\n'
    return body


# ---------------------------------------------------------------- canary-iot, deaf on telnet (round 7 O, with this round's pills)
IOT_HERO = ('<span class="c">canary-iot</span> is phoning home — but <b>deaf on telnet.</b>',
            'This morning\'s self-test at <b>04:00</b> reached ssh, smb and the portscan lure; <b>telnet :23 did not answer</b>. The agent is fine and the box is up, '
            'so a visitor on that port would go unseen. Run the test again after looking at the box; the next scheduled run is 04:00 tomorrow.')
SELFTEST = [('ssh', '22', True, 'marked'), ('telnet', '23', False, None), ('smb', '445', True, 'marked'), ('portscan', '', True, 'attributed'), ('ntp', '123', None, None)]
ST_HEAD = 'self-test · today 04:00:07 · <span class="r">failed</span> · 3 of 4'
ST_NOTE = ('Three grades of proof, all a pass: <b>marked</b> — the probe\'s marker came back in the event; <b>challenge-marked</b> — the marker was a signed answer to a challenge (vnc); '
           '<b>attributed</b> — no marker can travel, so the agent claims its own probe as it leaves and birdcage matches the claim. Untested is not a fault: the service is off on this canary.')
HIST_IOT = [('today 04:00', 'self-test failed · 18 h', 'telnet :23 did not answer; ssh, smb and portscan did. <span class="live">still failing</span> — no run since', 'live'),
            ('thu 3 sep 07:12', 'silent · 1 min', 'one heartbeat missed, back at 07:13 on its own', 'fault'),
            ('tue 1 sep 21:58', 'silent · 11 min', 'eleven heartbeats missed, back at 22:09 on its own', 'fault'),
            ('wed 12 aug 09:45', 'registered', 'first self-test passed 3 min 50 s after enrolment', 'ok'),
            ('wed 12 aug 09:41', 'enrolled', 'by avery, on iot, mockingbird 0.4.1', 'pend')]
FACTS_IOT = [('kind', 'honeypot'), ('lane', '<span class="c">iot</span> · 198.51.100.0/24'), ('address', '198.51.100.9'), ('listening', ports['iot']),
             ('lure only', 'portscan · ntp off'), ('heartbeat', 'every minute'), ('self-test', 'daily · 04:00'), ('enrolled', 'wed 12 aug 09:41 · by avery'),
             ('agent', 'mockingbird 0.4.1 · current'), ('token', 'rotated thu 3 sep · next in 25 h')]
# call 4: only pills with a handler behind them. The self-test and maintenance writes exist (#227); the mikroview pills wait for the link.
ACTS_IOT = '<span class="pill">run the self-test now ▸</span><span class="pill quiet">mark as maintenance</span>'
LOWER = 420


def ledger():
    boxes = ''
    for svc, port, ok, grade in SELFTEST:
        name = f'<div class="n">{svc}' + (f'<small>:{port}</small>' if port else '') + '</div>'
        if ok is None:
            boxes += f'<div class="svc un">{name}<div class="r">untested</div><div class="g">off on this canary</div></div>'
        elif ok:
            boxes += f'<div class="svc">{name}<div class="r">● answered</div><div class="g">{grade}</div></div>'
        else:
            boxes += f'<div class="svc no">{name}<div class="r">○ did not answer</div><div class="g">no proof</div></div>'
    return boxes


def thread(entries, more):
    h = ''.join(f'<div class="ev {cls}"><span class="t">{t}</span><b>{s}</b> — {x}</div>' for t, s, x, cls in entries)
    return f'<div class="thread">{h}<div class="more">{more}</div></div>'


def facts(rows_):
    return '<div class="facts">' + ''.join(f'<span>{k}</span><span>{v}</span>' for k, v in rows_) + '</div>'


def iot_1600(pruned):
    set_width(1520)
    parts = line_alone() + [axis(Y+42, QUIET_DAY)]
    body = chrome('failed', pruned, crumb='iot') + svg(parts)
    body += '  <div class="grp" style="top:70px">the cage › <span class="c">canary-iot</span> · sat 5 sep · <b>self-test failed</b></div>\n'
    body += f'  <div class="hero" style="top:94px">{IOT_HERO[0]}</div>\n  <div class="sub" style="top:134px">{IOT_HERO[1]}</div>\n'
    body += f'  <div class="col" style="top:{LOWER}px;left:54px;width:1000px"><h3>{ST_HEAD}</h3><div class="strip">{ledger()}</div><div class="strip-note">{ST_NOTE}</div></div>\n'
    body += f'  <div class="col" style="top:{LOWER+190}px;left:54px;width:860px"><h3>history · every state this canary has been in · newest first</h3>{thread(HIST_IOT, "enrolled 24 days ago · nothing earlier")}</div>\n'
    body += f'  <div class="col" style="top:{LOWER}px;left:1100px;width:400px"><h3>this canary</h3>{facts(FACTS_IOT)}<div class="acts" style="margin-top:16px">{ACTS_IOT}</div></div>\n'
    body += '  <div class="foot"><span>phoning home, delivering, <b>deaf on one port</b> — a canary that cannot hear a visitor is no canary on that port</span></div>\n'
    body += f'  <div class="legend" style="top:912px">{LEGEND_IOT}</div>\n'
    return body


def iot_flow(pruned):
    set_width(1200)
    parts = line_alone() + [axis(Y+42, QUIET_DAY)]
    y0 = Y - 120
    band = f'<svg class="band" viewBox="0 {y0} 1280 {Y+62-y0}" aria-hidden="true">' + '\n'.join(parts) + '</svg>'
    body = chrome('failed', pruned, crumb='iot')
    body += '  <div class="main">\n'
    body += '  <div class="grp">the cage › <span class="c">canary-iot</span> · sat 5 sep · <b>self-test failed</b></div>\n'
    body += f'  <div class="hero">{IOT_HERO[0]}</div>\n  <div class="sub">{IOT_HERO[1]}</div>\n' + band
    body += f'  <div class="col" style="margin-top:14px"><h3>{ST_HEAD}</h3><div class="strip">{ledger()}</div><div class="strip-note">{ST_NOTE}</div></div>\n'
    body += (f'  <div class="two"><div class="col"><h3>history · every state this canary has been in · newest first</h3>{thread(HIST_IOT, "enrolled 24 days ago · nothing earlier")}</div>'
             f'<div class="col"><h3>this canary</h3>{facts(FACTS_IOT)}<div class="acts" style="margin-top:16px">{ACTS_IOT}</div></div></div>\n')
    body += f'  <div class="legend">{LEGEND_IOT}</div>\n'
    body += '  <div class="foot"><span>phoning home, delivering, <b>deaf on one port</b> — a canary that cannot hear a visitor is no canary on that port</span></div>\n'
    body += '  </div>\n  <div class="fold"><span>800 px · the window\'s bottom edge · the rest scrolls</span></div>\n'
    return body


# ---------------------------------------------------------------- the empty install (call 2, one proposal)
STEPS = [('once', 'Give the cage its two addresses — where an admin approval and a release each go.',
          'birdcage settings set admin_approval_address "ops@example.net"', 'and the same for <code>release_address</code>. Enrolment refuses to mint a token until both are set.'),
         ('once', 'Tell the canaries where this cage is.', 'BIRDCAGE_ADVERTISE_HOST=birdcage.example.net', 'in birdcage\'s own environment, before it starts.'),
         ('each', 'Name the canary and the lane it watches.', 'birdcage agent enrol --name canary-lan --lane lan',
          'prints one <code>docker run</code> to paste on the canary host, and how long its token lasts. The trace starts with its first heartbeat.')]


def empty_1600(pruned):
    set_width(1520)
    X1 = G['X1']
    parts = [f'<line x1="{X1}" y1="{BAND[0]-60}" x2="{X1}" y2="{BAND[-1]+40}" class="brink"/>',
             f'<text x="{(X0+X1)/2:.0f}" y="{BAND[1]+4}" class="bl it" text-anchor="middle">the trace runs here once a canary phones home — one line per canary, its visitors rising from it</text>',
             axis(BAND[-1]+42, FIRST_DAY, 'NOW · 09:12:04')]
    body = chrome('empty', pruned, canaries=()) + svg(parts)
    body += '  <div class="grp" style="top:70px">the cage · mon 10 aug · 09:12:04</div>\n'
    body += '  <div class="hero" style="top:94px">No canaries are enrolled yet.</div>\n'
    body += '  <div class="sub" style="top:134px">The cage is empty, not quiet: nothing is being watched. Three commands on the machine running birdcage put the first canary on the trace.</div>\n'
    st = ''.join(f'<span class="k">{k}</span><span><b>{t}</b><br><code>{c}</code><span class="why">{w}</span></span>' for k, t, c, w in STEPS)
    body += f'  <div class="steps" style="top:420px">{st}</div>\n'
    body += '  <div class="grp" style="top:736px">events · none yet</div>\n'
    body += '  <div class="quiet-line" style="top:760px">Nothing yet. The cage has heard no heartbeat and no visitor; the first event here will be a canary\'s first heartbeat.</div>\n'
    body += '  <div class="foot"><span><b>nothing enrolled</b> · nothing watched yet — the cage is empty, not quiet</span></div>\n'
    body += f'  <div class="legend" style="top:912px">{LEGEND_CAGE}</div>\n'
    return body


# ---------------------------------------------------------------- the three pages (call 3, AO: build them)
AUDIT = [('today 21:40:12', 'avery', 'self-test requested', 'canary-iot — after this morning\'s failure; the run passed 4 of 4 at 21:40:31', 'ok'),
         ('thu 10 sep 04:00', 'birdcage', 'token rotated', 'canary-iot — on the weekly schedule', 'ok'),
         ('tue 8 sep 09:02', 'avery', 'maintenance ended', 'canary-iot — back from the router change, two hours early', 'ok'),
         ('tue 8 sep 08:10', 'avery', 'maintenance set', 'canary-iot — until 11:00 · "router firmware on the iot vlan"', 'fault'),
         ('thu 3 sep 04:00', 'birdcage', 'token rotated', 'canary-iot — on the weekly schedule', 'ok'),
         ('wed 2 sep 17:25', 'avery', 'settings updated', 'canary-iot — <span class="ip">segment_profile=office</span>', 'ok'),
         ('wed 12 aug 09:45', 'canary-iot', 'enrolment provisioned', 'certificate issued · bearer token minted · pending its first self-test', 'ok'),
         ('wed 12 aug 09:41', 'avery', 'deploy token minted', 'canary-iot on iot — <span class="ip">agent enrol --name canary-iot --lane iot</span>', 'ok'),
         ('mon 10 aug 09:12', 'avery', 'settings set', 'admin_approval_address · release_address — the first thing done on this cage', 'ok')]


def visitors_page(pruned):
    body = chrome('night', pruned, tab=1)
    body += '  <div class="grp" style="top:70px">visitors · fri 12 sep · 14 days · <b>4 addresses</b> · newest first</div>\n'
    body += '  <div class="hero" style="top:94px">Four addresses in a fortnight — <b class="r">one is walking the cage right now.</b></div>\n'
    body += ('  <div class="sub" style="top:134px">One row per address, the newest first; the dots are the canaries it touched. <b>raw lines</b> opens what the canaries logged, verbatim, under the row. '
             'Nothing here blocks or clears: birdcage reports, mikroview acts.</div>\n')
    body += rows(EVENTS_NIGHT, 230, raw_after=0)
    body += '  <div class="quiet-line" style="top:730px">The ten days before yesterday: quiet. Nothing older than the window; change the range above to look further back.</div>\n'
    body += '  <div class="foot"><span>four visitors in fourteen days · <span class="r">one still arriving</span> · one already blocked by the community</span></div>\n'
    return body


def audit_page(pruned):
    body = chrome('night', pruned, tab=2)
    body += '  <div class="grp" style="top:70px">audit log · fri 12 sep · 14 days · <b>9 entries</b> · newest first</div>\n'
    body += '  <div class="hero" style="top:94px">Nine actions in a fortnight; the last was <b>avery</b> asking canary-iot to test itself, <b>21:40</b> tonight.</div>\n'
    body += ('  <div class="sub" style="top:134px">Everything an account or the cage itself did, append-only: who, what, to which canary, and the reason given. '
             'Reading is all this page does — nothing here can be edited or removed, by anyone.</div>\n')
    h = ''.join(f'<div class="ev {cls}"><span class="t">{t}</span><span class="a">{a}</span><b>{s}</b> — {x}</div>' for t, a, s, x, cls in AUDIT)
    body += f'  <div class="col" style="top:220px;left:54px;width:1180px"><div class="thread">{h}<div class="more">the fortnight before: 14 more · three canaries enrolled, one scanner approved</div></div></div>\n'
    body += (f'  <div class="col" style="top:220px;left:1270px;width:260px"><h3>in this window</h3>{facts([("by avery", "6"), ("by the cage", "2"), ("by a canary", "1"), ("sign-ins", "none recorded"), ("refused", "none")])}'
             '<div class="strip-note" style="margin-top:14px">Sign-ins are gauntlet\'s to record; they join this log when the two are wired together.</div></div>\n')
    body += '  <div class="foot"><span>nine actions · <b>six by avery</b> · nothing refused, nothing removed</span></div>\n'
    return body


def settings_page(pruned):
    body = chrome('night', pruned, tab=3)
    body += '  <div class="grp" style="top:70px">settings · fri 12 sep</div>\n'
    body += '  <div class="hero" style="top:94px">The cage is set on its host; this page reads it back.</div>\n'
    body += ('  <div class="sub" style="top:134px">Every value below comes from <code>birdcage settings</code>, the environment or the sign-in store, and changes there. '
             'The dashboard writes two things only — a self-test now, and a maintenance window — from a canary\'s own page.</div>\n')
    cols = [
        ('the cage', [('version', '0.2.0'), ('image', '<span class="host">ghcr.io/… @sha256:d288c644</span>'), ('reached at', 'birdcage.example.net:8444'), ('storage', 'sqlite · 41 MB'),
                      ('findings kept', '90 days'), ('canaries', '4 honeypots · 0 scanners')]),
        ('schedules', [('self-test', '<span class="ok">on</span> · daily 04:00'), ('token rotation', 'weekly · thu 04:00'), ('self-test follows rotation', 'off'),
                       ('history tick', 'every minute'), ('last tick', '22:04:00')]),
        ('mail and approvals', [('approvals go to', 'ops@example.net'), ('releases go to', 'release@example.net'), ('signing domain', 'example.net'),
                                ('outbound mail', '<span class="ok">delivering</span> · last 03:12'), ('approval mailbox', 'polled 4 min ago'), ('crowdsec', '<span class="ok">registered</span> · 1 ban published')]),
        ('sign-in', [('accounts', 'avery · admin<br>sam · viewer'), ('second factor', 'required'), ('sso', 'not configured'), ('session idle', '30 min'), ('passkeys', '1 · avery')]),
    ]
    for i, (h3, rows_) in enumerate(cols):
        left, w = 54 + i*370, 340
        body += f'  <div class="col" style="top:220px;left:{left}px;width:{w}px"><h3>{h3}</h3>{facts(rows_)}</div>\n'
    body += ('  <div class="col" style="top:500px;left:54px;width:1180px"><h3>to change any of these</h3><div class="steps" style="position:static;width:auto">'
             '<span class="k">host</span><span><b>Settings</b> · <code>birdcage settings set &lt;key&gt; &lt;value&gt;</code><span class="why">the two addresses, the signing domain, both schedules</span></span>'
             '<span class="k">env</span><span><b>Environment</b> · <code>BIRDCAGE_ADVERTISE_HOST</code>, storage, TLS, mail, the mailbox, CrowdSec<span class="why">docs/configuration.md; a restart picks them up</span></span>'
             '<span class="k">host</span><span><b>Accounts</b> · <code>birdcage auth …</code> and the sign-in door\'s own screens for a second step<span class="why">gauntlet\'s store (ADR-0016)</span></span>'
             '</div></div>\n')
    body += '  <div class="foot"><span>four canaries · <span class="ok">mail delivering</span> · self-test and rotation on schedule · nothing here is editable from the browser</span></div>\n'
    return body


# ---------------------------------------------------------------- the about sheet (call 4, the i button; AP: where the three pages' facts live)
def about_sheet(pruned):
    set_width(1520)
    parts, _ = trace()
    parts.append(axis(BAND[-1]+42, QUIET_DAY))
    body = chrome('quiet', pruned) + svg(parts)
    body += '  <div class="grp" style="top:70px">the cage · sat 5 sep · 22:04:31</div>\n'
    body += '  <div class="hero" style="top:94px">Quiet for <b class="ok">23 days</b>.</div>\n'
    body += ('  <div class="sub" style="top:134px">Nothing has touched a canary since <b>Thu 13 Aug</b> — one touch on canary-guest :23 from '
             '<span class="ip">198.51.100.200</span>, cleared with a note. The four canaries have phoned home every minute since; the newest heartbeat was three seconds ago.</div>\n')
    body += f'  <div class="tiles" style="top:{TILE_TOP}px">\n' + ''.join(tile(c, f'<span class="ok">● {beat_off[c]} s</span> · every minute · quiet 23 d', '0', 'hits · 14 d') for c in lane) + '  </div>\n'
    body += '  <div class="dim"></div>\n'
    where = ('<h3>what is not on the dashboard yet</h3>'
             '<p><b>Visitors</b> — every address that touched a canary is in the events under the trace, newest first, with its raw lines. A page of its own is #168.</p>'
             '<p><b>Audit log</b> — every admin action is written, append-only, to the database. Nothing reads it back yet; a page here needs <code>GET /api/audit</code>.</p>'
             '<p><b>Settings</b> — set on the host with <code>birdcage settings set</code> and the environment (docs/configuration.md). The dashboard writes only a self-test and a maintenance window.</p>'
             ) if pruned else ('<h3>reading the trace</h3><p>A line is a canary\'s heartbeat; a rise is a visitor, its words at the top; a drop is silence, in ink. '
                               'Green means ok, amber only ever means now, red is a flagged visitor. The right edge is the brink: now.</p>')
    body += (f'  <div class="sheet" role="dialog" aria-label="about birdcage"><span class="x">esc · close</span><h2>BIRD<em>CAGE</em></h2><div class="v">{VERSION}</div>'
             '<p>A cage of canaries that report what touches them. Birdcage reports; blocking is mikroview\'s. Signed in as <b>avery</b>, admin.</p>'
             f'{where}<h3>this instance</h3><p>reached at <code>birdcage.example.net:8444</code> · sqlite · 4 canaries · self-test daily 04:00 · mail delivering</p></div>\n')
    body += '  <div class="foot"><span>twenty-three quiet days · <span class="ok">all four phoning home</span> · nothing to act on</span></div>\n'
    body += f'  <div class="legend" style="top:912px">{LEGEND_CAGE}</div>\n'
    return body


# ---------------------------------------------------------------- assemble
def win(body):
    return f'  <div class="zoom">\n{body}  </div>\n'


AO = [('empty', 'a new admin, nothing enrolled', 'SCENE 1 · THE EMPTY INSTALL', lambda: empty_1600(False), ''),
      ('night-1280', 'the sweep night in a 1280x800 window, scaled to fit', 'SCENE 2 · THE SWEEP NIGHT · 1280 × 800, SCALED TO FIT', lambda: win(cage_night_1600(False)), 'win'),
      ('iot-1280', 'canary-iot deaf on telnet in a 1280x800 window, scaled to fit', 'SCENE 3 · CANARY-IOT · 1280 × 800, SCALED TO FIT', lambda: win(iot_1600(False)), 'win'),
      ('visitors', 'the visitors page: one row per address', 'SCENE 4 · VISITORS', lambda: visitors_page(False), ''),
      ('audit', 'the audit log page: a thread of admin actions', 'SCENE 5 · AUDIT LOG', lambda: audit_page(False), ''),
      ('settings', 'the settings page: read back from the host', 'SCENE 6 · SETTINGS', lambda: settings_page(False), ''),
      ('about', 'the i button: the about sheet over the quiet cage', 'SCENE 7 · THE i BUTTON', lambda: about_sheet(False), '')]
AP = [('empty', 'a new admin, nothing enrolled; the deck lists only the cage', 'SCENE 1 · THE EMPTY INSTALL', lambda: empty_1600(True), ''),
      ('night-1280', 'the sweep night reflowed at 1280 wide; the window ends at 800', 'SCENE 2 · THE SWEEP NIGHT · 1280 WIDE, SCROLLING', lambda: cage_night_flow(True), 'flow'),
      ('iot-1280', 'canary-iot deaf on telnet reflowed at 1280 wide', 'SCENE 3 · CANARY-IOT · 1280 WIDE, SCROLLING', lambda: iot_flow(True), 'flow'),
      ('about', 'the i button: where visitors, the audit log and settings live until their pages exist', 'SCENE 4 · THE i BUTTON · WHERE THE REST LIVES', lambda: about_sheet(True), '')]

for letter, name, fname, scenes in [('ao', 'Scale to fit · the full cage', 'direction-ao-scale-full-cage.html', AO),
                                    ('ap', 'Reflow · the cage pruned', 'direction-ap-reflow-pruned.html', AP)]:
    html = page(f'Birdcage · round 19 · {letter.upper()} · {name}',
                [scene(f'{letter}-{m}', f'{name}: {aria}', fn(), f'{letter.upper()} · {name.upper()} · {tag}', cls) for m, aria, tag, fn, cls in scenes])
    open(fname, 'w').write(html)
print('ok')
