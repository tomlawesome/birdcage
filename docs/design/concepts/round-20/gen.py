#!/usr/bin/env python3
"""Round 20: the Visitors page (#257). ADR-0018 took Visitors out of the chrome until
it had a read API; GET /api/visitors exists, so the page comes back with its own
round. The shell (ADR-0004) and the reflow (ADR-0018) are carried forward verbatim
by executing round 19's generator without its file-writing loop. Three directions
answer one call: what a visitors page shows that the cage page's events do not.
Generates direction-aq-*.html, direction-ar-*.html, direction-as-*.html.
Run here: python3 gen.py"""
import os
from datetime import timedelta

HERE = os.path.dirname(os.path.abspath(__file__))
R19 = {}
exec(open(os.path.join(HERE, '..', 'round-19', 'gen.py')).read().split('for letter, name, fname, scenes in')[0], R19)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input; importing it would re-run its file-writing loop
for _n in ('NOW', 'QUIET_DAY', 'NIGHT_DAY', 'lane', 'kind', 'NIGHT_HITS', 'set_width', 'trace', 'axis', 'BAND', 'CSS',
           'STATUS', 'night_tiles', 'rows', 'raw_block', 'EVENTS_NIGHT', 'RAW_SWEEP', 'dots', 'page', 'scene', 'NIGHT_SUB', 'repeat'):
    globals()[_n] = R19[_n]

# ---------------------------------------------------------------- data story: the eight addresses (rounds 1-7 + four older ones for 90 d)
D = 86400
ENROLLED_AGO = 31*D + (NOW - (9*3600 + 45*60))          # wed 12 aug 09:45, the audit log's "enrolment provisioned"
SWEEP_HITS = [(0, 'guest'), (29, 'guest'), (164, 'iot'), (453, 'srv'), (477, 'srv'), (531, 'lan'), (532, 'lan')]
OLD_SWEEP_BASE = 24*D - (23*3600 + 40*60 + 12 - NOW)      # wed 19 aug 23:40:12
OLD_SWEEP = [(OLD_SWEEP_BASE - s, c) for s, c in [(0, 'lan'), (41, 'lan'), (88, 'srv'), (130, 'srv'), (177, 'lan'), (260, 'srv'), (301, 'guest'),
                                                   (402, 'guest'), (455, 'srv'), (540, 'lan'), (611, 'srv'), (758, 'guest')]]
OLD_REPEAT = [ENROLLED_AGO - (4*3600 + 17*60) - (d*D + k*(3*3600 + 7*60 + 11*(k % 5))) for d in range(6) for k in range(8)][:46]

# kind, address, hits [(ago, canary)], services, tried, client, the cage page's sentence, extra pill
VISITORS = [
    ('sw', '203.0.113.42', SWEEP_HITS, 'ssh · mysql', ['root / root', 'root / (empty)', 'root / password', 'root / toor', 'root / 123456', 'admin / admin'], 'libssh2 1.11',
     EVENTS_NIGHT[0][3], ''),
    ('rp', '198.51.100.7', [(a, 'iot') for a in repeat], 'smb', ['NTLM negotiate · guest / (empty)'], 'Windows 10 SMB2',
     EVENTS_NIGHT[1][3], '<span class="pill quiet">already blocked</span>'),
    ('in', '192.0.2.23', [(10389, 'lan'), (10407, 'lan')], 'http', ['GET /', 'GET /admin'], 'Firefox 130',
     EVENTS_NIGHT[2][3], ''),
    ('tc', '192.0.2.88', [(153951, 'srv')], 'ftp', ['anonymous / (a mail address as password)'], 'curl 8.4',
     EVENTS_NIGHT[3][3], ''),
    ('tc', '198.51.100.77', [(19*D + 71542, 'guest')], 'telnet', ['(banner read, no login)'], '',
     f'<span class="ip">198.51.100.77</span> read the <b>canary-guest :23</b> {dots(["guest"])} telnet banner once and sent nothing.', ''),
    ('sw', '203.0.113.9', OLD_SWEEP, 'ssh', ['root / admin', 'admin / 1234', 'pi / raspberry', 'ubnt / ubnt'], 'SSH-2.0-Go',
     f'<span class="ip">203.0.113.9</span> tried <b>three canaries</b> {dots(["lan","srv","guest"])} over ssh in thirteen minutes — router and camera defaults — and never came back.', ''),
    ('in', '192.0.2.140', [(30*D + 43140 - s, 'srv') for s in (0, 14, 31)], 'mysql', ['root / (empty)'], 'MySQL Workbench 8',
     f'<span class="ip">192.0.2.140</span>, the day after enrolment, tried <b>canary-srv :3306</b> {dots(["srv"])} as root with no password, three times, from inside.', ''),
    ('rp', '203.0.113.250', [(a, 'lan') for a in OLD_REPEAT], 'ssh', ['root / root'], 'libssh 0.9',
     f'<span class="ip">203.0.113.250</span> found <b>canary-lan :22</b> {dots(["lan"])} within five hours of the cage going up and knocked 46 times over six days, then stopped.', ''),
]
KIND_WORD = {'sw': '✱ SWEEP', 'rp': '✱ REPEAT', 'in': '✱ FROM INSIDE', 'tc': '▲ ONE TOUCH'}
KIND_LONG = {'sw': 'sweep', 'rp': 'repeat', 'in': 'from inside', 'tc': 'one touch'}
RANGE_S = {'14 d': 14*D, '90 d': 90*D}


def when(ago, day=NIGHT_DAY, secs=True):
    t, d = NOW - ago, 0
    while t < 0:
        t, d = t + D, d + 1
    hms = f'{t//3600:02d}:{t%3600//60:02d}' + (f':{t%60:02d}' if secs else '')
    if d == 0:
        return hms
    if d == 1:
        return f'yesterday {hms}'
    return f'{(day - timedelta(days=d)).strftime("%a %-d %b").lower()} {hms}'


def first_last(v):
    agos = [a for a, _ in v[2]]
    return max(agos), min(agos)


def span(v):
    f, l = first_last(v)
    s = f - l
    if s < 60:
        return 'once' if len(v[2]) == 1 else f'{s} s'
    if s < 3600:
        return f'{s//60} min'
    if s < D:
        return f'{s//3600} h'
    return f'{round(s/D)} days'


def can_counts(v):
    n = {}
    for _, c in v[2]:
        n[c] = n.get(c, 0) + 1
    return [(c, n[c]) for c in lane if c in n]


def dotcounts(v):
    return ''.join(f'<span class="cn"><i style="background:{lane[c]}"></i>{n}</span>' for c, n in can_counts(v))


def in_range(rng):
    return [v for v in VISITORS if first_last(v)[1] <= RANGE_S[rng]]


# ---------------------------------------------------------------- the when strip: linear across the chosen range, the right edge is now
def strip(v, rng, w, lanes=False, h=None):
    R = RANGE_S[rng]
    x = lambda ago: w * (1 - ago / R)
    col = kind[v[0]]
    out = []
    if lanes:
        ys = {c: 10 + i*22 for i, c in enumerate(lane)}
        h = h or 10 + 4*22 + 22
    else:
        ys, h = None, h or 22
    if R > ENROLLED_AGO:
        xe = x(ENROLLED_AGO)
        out.append(f'<rect x="0" y="0" width="{xe:.1f}" height="{h-14 if lanes else h}" fill="url(#hatch)" opacity=".5"/>')
        out.append(f'<line x1="{xe:.1f}" y1="0" x2="{xe:.1f}" y2="{h-14 if lanes else h}" stroke="var(--ink-3)" stroke-dasharray="2 3"/>')
    for k in range(1, int(R // (7*D)) + 1):
        xx = x(k*7*D)
        out.append(f'<line x1="{xx:.1f}" y1="0" x2="{xx:.1f}" y2="{h-14 if lanes else h}" stroke="var(--hair)"/>')
    if lanes:
        for c, y in ys.items():
            out.append(f'<line x1="0" y1="{y}" x2="{w}" y2="{y}" stroke="{lane[c]}" stroke-width="1" opacity=".35"/>')
            out.append(f'<text x="-10" y="{y+3}" class="bandlab" fill="{lane[c]}" text-anchor="end">canary-{c}</text>')
        out.append(f'<line x1="{w}" y1="0" x2="{w}" y2="{h-14}" class="brink"/>')
        for ago, c in v[2]:
            out.append(f'<rect x="{min(x(ago), w-1.6)-.8:.1f}" y="{ys[c]-7}" width="1.6" height="14" fill="{col}" opacity=".95"/>')
        lab0 = (NIGHT_DAY - timedelta(seconds=R)).strftime('%a %-d %b').lower()
        out.append(f'<text x="0" y="{h-1}" class="ax">{lab0} · {rng} ago</text>')
        if R > ENROLLED_AGO:
            out.append(f'<text x="{x(ENROLLED_AGO):.1f}" y="{h-1}" class="ax" text-anchor="middle">the cage goes up · wed 12 aug</text>')
        out.append(f'<text x="{w}" y="{h-1}" class="ax now" text-anchor="end">NOW · 22:04:31</text>')
    else:
        out.append(f'<line x1="0" y1="{h/2}" x2="{w}" y2="{h/2}" stroke="var(--hair-2)"/>')
        out.append(f'<line x1="{w}" y1="0" x2="{w}" y2="{h}" class="brink"/>')
        for ago, _ in v[2]:
            out.append(f'<rect x="{min(x(ago), w-1.6)-.7:.1f}" y="3" width="1.4" height="{h-6}" fill="{col}" opacity=".95"/>')
    return (f'<svg class="when" width="{w + (110 if lanes else 0)}" height="{h}" viewBox="{-110 if lanes else 0} 0 {w + (110 if lanes else 0)} {h}" aria-hidden="true" style="overflow:visible">'
            f'<defs><pattern id="hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="6" stroke="var(--ink-3)" stroke-width="1"/></pattern></defs>'
            + ''.join(out) + '</svg>')


# ---------------------------------------------------------------- chrome: the rail gets VISITORS back; the count in the status strip is the link
CSS20 = CSS + """
  /* round 20: the visitors page, in the reflowed shell (ADR-0018) */
  .scene.flow { width: 1600px; min-height: 1000px; height: auto; }
  .flow .fold { top: 1000px; } .flow .fold span { left: 34px; } .flow .main { padding: 70px 80px 0 54px; }
  .flow .deck { top: 50%; }
  .deck .pg { margin-top: 14px; }
  .status .vl { color: var(--ink); text-decoration: underline dotted var(--accent); text-underline-offset: 3px; }
  .status .vl.on { text-decoration: none; background: var(--raised); border: 1px solid var(--hair-2); border-radius: 4px; padding: 2px 9px; }
  .cn { font: 10.5px var(--mono); color: var(--ink-2); margin-right: 9px; white-space: nowrap; }
  .cn i { display: inline-block; width: 7px; height: 7px; border-radius: 50%; margin-right: 3px; vertical-align: 0; }
  .when { display: block; overflow: visible; }
  .colh { display: grid; column-gap: 16px; align-items: end; height: 26px; margin-top: 22px; margin-left: -14px; padding-left: 14px; border-bottom: 1px solid var(--hair-2);
    font: 600 9.5px var(--mono); letter-spacing: .16em; color: var(--ink-3); text-transform: uppercase; }
  .colh .nw { color: var(--now); }
  .hint { font: italic 12px var(--sans); color: var(--ink-3); margin-top: 10px; }
  .callout { position: absolute; padding: 6px 10px; border: 1px dashed var(--accent); border-radius: 6px; font: 11.5px var(--sans); color: var(--accent); background: rgba(6,8,14,.85); z-index: 12; white-space: nowrap; }
  .callout::before { content: ''; position: absolute; width: 1px; background: var(--accent); }
  .ring { position: absolute; border: 1px dashed var(--accent); border-radius: 6px; z-index: 11; }

  /* AQ · the register */
  .reg { display: grid; grid-template-columns: 124px 136px 118px 150px 56px 150px 1fr 108px; column-gap: 16px; align-items: center; }
  .reg.r { position: relative; min-height: 54px; padding: 11px 0 11px 14px; margin-left: -14px; border-bottom: 1px solid var(--hair); }
  .reg.r::before { content: ''; position: absolute; left: 0; top: 10px; bottom: 10px; width: 3px; border-radius: 2px; background: var(--k); }
  .reg.k-sw { --k: var(--sweep); } .reg.k-rp { --k: var(--repeat); } .reg.k-in { --k: var(--inside); } .reg.k-tc { --k: var(--touch); }
  .reg .t { font: 11px var(--mono); color: var(--ink); } .reg .t small { display: block; font: 10px var(--mono); color: var(--ink-3); margin-top: 2px; }
  .reg .t small.live { color: var(--alarm); }
  .reg .ip { font: 12.5px var(--mono); color: var(--ink); }
  .reg .kind { font: 700 11px var(--mono); letter-spacing: .06em; color: var(--k); white-space: nowrap; }
  .reg .kind small { display: block; font: 10px var(--mono); color: var(--ink-3); letter-spacing: 0; margin-top: 3px; font-weight: 500; }
  .reg .hits { font: 600 15px var(--sans); color: var(--ink); letter-spacing: -.02em; }
  .reg .tried { font: 11px var(--mono); color: var(--ink-2); line-height: 1.5; } .reg .tried small { color: var(--ink-3); font-family: var(--sans); font-style: italic; }
  .reg .tried b { color: var(--ink-3); font-weight: 500; }
  .reg .acts { justify-content: flex-end; }
  .flow .raw.reg-raw { padding-left: 140px; margin-left: -14px; }

  /* AR · one address at a time */
  .two20 { display: grid; grid-template-columns: 440px 1fr; column-gap: 48px; margin-top: 24px; align-items: start; }
  .list .li { position: relative; display: grid; grid-template-columns: 150px 1fr; column-gap: 12px; row-gap: 3px; align-items: baseline; padding: 11px 14px 11px 16px; margin-left: -14px; border-bottom: 1px solid var(--hair); }
  .list .li::before { content: ''; position: absolute; left: 0; top: 10px; bottom: 10px; width: 3px; border-radius: 2px; background: var(--k); }
  .list .li.sel { background: var(--raised); border-radius: 0 8px 8px 0; border-bottom-color: transparent; }
  .list .li.sel::after { content: '▸'; position: absolute; right: 12px; top: 50%; transform: translateY(-50%); color: var(--accent); font: 12px var(--mono); }
  .li.k-sw { --k: var(--sweep); } .li.k-rp { --k: var(--repeat); } .li.k-in { --k: var(--inside); } .li.k-tc { --k: var(--touch); }
  .li .ip { font: 12.5px var(--mono); color: var(--ink); } .li .kind { font: 700 10.5px var(--mono); letter-spacing: .06em; color: var(--k); }
  .li .meta { font: 10.5px var(--mono); color: var(--ink-3); } .li .meta b { color: var(--ink-2); font-weight: 500; }
  .list .lh { font: 600 9.5px var(--mono); letter-spacing: .16em; color: var(--ink-3); text-transform: uppercase; padding: 0 0 8px; border-bottom: 1px solid var(--hair-2); }
  .dossier { padding-top: 2px; }
  .dossier h2 { margin: 0; font: 500 24px var(--mono); color: var(--ink); letter-spacing: -.01em; }
  .dossier h2 .kind { font: 700 11px var(--mono); letter-spacing: .06em; margin-left: 14px; vertical-align: 4px; }
  .dossier h2 .live { font: 600 11px var(--sans); color: var(--alarm); margin-left: 10px; vertical-align: 4px; }
  .dossier .say { margin-top: 8px; font: 13px/1.55 var(--sans); color: var(--ink-2); max-width: 760px; } .dossier .say b { color: var(--ink); font-weight: 600; }
  .dossier .lanes { margin: 22px 0 6px; }
  .dossier .facts { display: grid; grid-template-columns: 110px 1fr 110px 1fr; column-gap: 14px; row-gap: 9px; margin-top: 18px; max-width: 820px; font: 12.5px var(--sans); color: var(--ink-2); }
  .dossier .facts .k { font: 600 9.5px var(--mono); letter-spacing: .14em; color: var(--ink-3); text-transform: uppercase; padding-top: 3px; }
  .dossier .facts .v { color: var(--ink); } .dossier .facts .v.m { font: 12px var(--mono); } .dossier .facts .v small { color: var(--ink-3); font: 11px var(--sans); }
  .dossier .facts .wide { grid-column: 2 / 5; }
  .dossier .acts { margin-top: 16px; }
  .dossier .raw { padding-left: 0; margin-top: 8px; border-top: 1px solid var(--hair); }
  .dossier .raw .l { grid-template-columns: 150px 110px 90px 1fr; }

  /* AS · the rows, continued */
  .flow .row.v { position: relative; height: auto; min-height: 70px; padding: 12px 0 12px 14px; grid-template-columns: 92px 132px 1fr 300px auto; align-items: center; }
  .row.v .fx { margin-top: 7px; font: 10.5px var(--mono); color: var(--ink-3); line-height: 1.7; } .row.v .fx b { color: var(--ink-2); font-weight: 500; }
  .row.v .fx .sep { margin: 0 6px; color: var(--ink-3); opacity: .6; }
  .row.v .wh { font: 9.5px var(--mono); color: var(--ink-3); letter-spacing: .08em; text-align: right; margin-top: 4px; }
  .row.v .wh .nw { color: var(--now); }
  .flow .raw.v-raw { padding-left: 254px; }
"""


def chrome20(status, on_visitors, rng, crumb=''):
    """ADR-0018's pruned deck -- the cage and its canaries -- with VISITORS back under them as a page of its own.
    The status strip's count is the other way in; on the visitors page it reads as the chip the range chips use."""
    rg = ''.join(f'<span{" class=on" if r == rng else ""}>{r}</span>' for r in ['15 m', '1 h', '24 h', '14 d', '90 d'])
    st = STATUS[status]
    st = st.replace('<span>4 visitors</span>', f'<span class="vl{" on" if on_visitors else ""}">4 visitors</span>') \
           .replace('<span>0 visitors · 14 d</span>', f'<span class="vl{" on" if on_visitors else ""}">0 visitors</span>')
    if status == 'night' and rng == '90 d':
        st = st.replace('4 visitors', '8 visitors')
    items = ['<span class="on">THE CAGE</span>' if not (on_visitors or crumb) else '<span>THE CAGE</span>'] + \
            [f'<span class="k-{c}{" on" if crumb == c else ""}">canary-{c}</span>' for c in lane] + \
            [f'<span class="pg{" on" if on_visitors else ""}">VISITORS</span>']
    return (f'  <div class="wordmark">BIRD<em>CAGE</em></div>\n'
            f'  <div class="status"><div class="ranges">{rg}</div>{st}<span class="who">avery (admin)</span></div>\n'
            f'  <div class="deck">{"".join(items)}</div>\n')


# ---------------------------------------------------------------- the words every direction shares
HEAD = {
    '14 d': ('visitors · fri 12 sep · 14 d · <b>4 addresses</b> · newest first',
             'Four addresses in a fortnight — <b class="r">one is walking the cage right now.</b>',
             'Every address that has touched a canary in the range, the most recently seen first: what it tried, which canaries, how often, '
             'and when it was first and last seen. The cage page\'s events are these same rows; <b>raw lines</b> opens what the canaries logged, '
             'verbatim. Nothing here blocks or clears: birdcage reports, mikroview acts.',
             'four addresses in fourteen days · <span class="r">one still arriving</span> · one already blocked by the community'),
    '90 d': ('visitors · fri 12 sep · 90 d · <b>8 addresses</b> · newest first',
             'Eight addresses since the cage went up on 12 August — <b>its whole life fits inside ninety days.</b>',
             'The first came within five hours of enrolment. Fifty-nine of the ninety days are before the cage existed: they are hatched on '
             'every strip, not counted. The four from this fortnight are at the top, unchanged.',
             'eight addresses · that is every address there has been · nothing is older than the cage'),
    'quiet': ('visitors · sat 5 sep · 14 d · <b>0 addresses</b>',
              '<b class="ok">No address has touched a canary in fourteen days.</b>',
              'Four canaries phoning home and nobody knocking is the cage working, not the page failing. Widen the range to <b>90 d</b> '
              'to see the four addresses from August.',
              'nothing to list · <span class="ok">quiet is the cage working</span>'),
}


def head(key):
    g, h, s, _ = HEAD[key]
    return f'  <div class="grp">{g}</div>\n  <div class="hero">{h}</div>\n  <div class="sub">{s}</div>\n'


def foot(key):
    return f'  <div class="foot"><span>{HEAD[key][3]}</span></div>\n'


def raw_for(v, cls):
    if v[1] == '203.0.113.42':
        return raw_block(None, 'seven lines · every hit this address made, newest first · what the canary logged, verbatim').replace('class="raw"', f'class="raw {cls}"')
    return ''


def quiet_page(body_mid):
    body = chrome20('quiet', True, '14 d') + '  <div class="main">\n' + head('quiet')
    body += body_mid
    body += '  <div class="quiet-line" style="margin-top:28px">The list is empty because the range is; change it above. Older than 90 days is kept, not shown — <code>birdcage visitors --since</code> reads it from the same API.</div>\n'
    return body + foot('quiet') + '  </div>\n'


# ---------------------------------------------------------------- AQ · the register: facts in columns, one line per address
REG_COLS = ['last seen', 'address', 'kind', 'canaries · hits', 'hits', 'first seen', 'what it tried', '']


def reg_row(v, rng, open_raw):
    k, ip, hits, svc, tried, client, _, extra = v
    f, l = first_last(v)
    live = l < 300
    last = f'{when(l)}<small class="{"live" if live else ""}">{"still arriving" if live else (str(len(set(a//D for a, _ in hits))) + " days" if k == "rp" else span(v))}</small>'
    first = f'{when(f)}<small>{svc}</small>'
    shown = tried[:3]
    more = f' <small>+{len(tried)-3} more</small>' if len(tried) > 3 else ''
    tr = ' <b>·</b> '.join(shown) + more + (f'<br><small>{client}</small>' if client else '')
    pill = '<span class="pill open">raw lines ▾</span>' if open_raw else '<span class="pill">raw lines ▸</span>'
    cans = dotcounts(v) + f'<small style="color:var(--ink-3);font:10px var(--mono)">{len(can_counts(v))} of 4</small>'
    return (f'  <div class="reg r k-{k}"><div class="t">{last}</div><div class="ip">{ip}</div><div class="kind">{KIND_WORD[k]}</div>'
            f'<div class="cans">{cans}</div><div class="hits">{len(hits)}</div><div class="t">{first}</div><div class="tried">{tr}</div>'
            f'<div class="acts">{pill}{extra if not open_raw else ""}</div></div>\n' + (raw_for(v, 'reg-raw') if open_raw else ''))


def aq(rng, key):
    body = chrome20('night', True, rng) + '  <div class="main">\n' + head(key)
    body += '  <div class="colh reg">' + ''.join(f'<span>{c}</span>' for c in REG_COLS) + '</div>\n'
    for i, v in enumerate(in_range(rng)):
        body += reg_row(v, rng, open_raw=(i == 0 and rng == '14 d'))
    if rng == '14 d':
        body += '  <div class="hint">The ten days before yesterday: quiet. Nothing older than the window; change the range above to look further back.</div>\n'
    else:
        body += '  <div class="hint">That is every address since enrolment. The list pages by last seen when there are more than fifty: an <b>older ▸</b> pill appears under the last row.</div>\n'
    return body + foot(key) + '  </div>\n'


# ---------------------------------------------------------------- AR · one address at a time: a list on the left, the address's dossier on the right
def list_item(v, sel):
    k, ip, hits = v[0], v[1], v[2]
    f, l = first_last(v)
    live = l < 300
    return (f'    <div class="li k-{k}{" sel" if sel else ""}"><span class="ip">{ip}</span><span class="kind">{KIND_WORD[k]}</span>'
            f'<span class="meta">{"<b style=color:var(--alarm)>still arriving</b>" if live else when(l, secs=False)}</span>'
            f'<span class="meta"><b>{len(hits)}</b> hits · {dotcounts(v)}</span></div>\n')


def dossier(v, rng):
    k, ip, hits, svc, tried, client, say, extra = v
    f, l = first_last(v)
    live = l < 300
    cans = ''.join(f'<span class="cn"><i style="background:{lane[c]}"></i>canary-{c} × {n}</span>' for c, n in can_counts(v))
    days = len(set(a//D for a, _ in hits))
    out = f'  <div class="dossier">\n    <h2>{ip}<span class="kind" style="color:{kind[k]}">{KIND_WORD[k]}</span>{"<span class=live>still arriving</span>" if live else ""}</h2>\n'
    out += f'    <div class="say">{say}</div>\n'
    out += f'    <div class="lanes">{strip(v, rng, 760, lanes=True)}</div>\n'
    out += ('    <div class="facts">'
            f'<span class="k">first seen</span><span class="v m">{when(f)}</span><span class="k">last seen</span><span class="v m">{when(l)}</span>'
            f'<span class="k">hits</span><span class="v"><b>{len(hits)}</b> <small>over {span(v)}{" · " + str(days) + " distinct days" if days > 1 and "day" not in span(v) else ""}</small></span>'
            f'<span class="k">services</span><span class="v m">{svc}</span>'
            f'<span class="k">canaries</span><span class="v wide">{cans}</span>'
            f'<span class="k">what it tried</span><span class="v m wide">{" · ".join(tried)}</span>'
            + (f'<span class="k">said it was</span><span class="v m wide">{client}</span>' if client else '')
            + '</div>\n')
    opened = ip == '203.0.113.42'
    out += f'    <div class="acts"><span class="pill{" open" if opened else ""}">raw lines {"▾" if opened else "▸"}</span>{extra}</div>\n'
    if opened:
        out += raw_for(v, '').replace('  <div class="raw"', '    <div class="raw"')
    return out + '  </div>\n'


def ar(rng, key, sel_ip):
    vs = in_range(rng)
    body = chrome20('night', True, rng) + '  <div class="main">\n' + head(key)
    body += '  <div class="two20">\n  <div class="list">\n'
    body += f'    <div class="lh">{len(vs)} addresses · newest first · pick one</div>\n'
    for v in vs:
        body += list_item(v, v[1] == sel_ip)
    body += '  </div>\n'
    body += dossier(next(v for v in vs if v[1] == sel_ip), rng)
    body += '  </div>\n'
    return body + foot(key) + '  </div>\n'


# ---------------------------------------------------------------- AS · the rows, continued: the cage page's rows, with the facts under each sentence and a when strip
def as_row(v, rng, open_raw):
    k, ip, hits, svc, tried, client, say, extra = v
    f, l = first_last(v)
    live = l < 300
    t = f'{when(l) if not live else when(l)}<small>{"still arriving" if live else span(v)}</small>'
    kd = f'{KIND_WORD[k]}<small>{len(hits)}× · {len(can_counts(v))} of 4</small>'
    facts = (f'<b>first</b> {when(f)}<span class="sep">·</span><b>last</b> {when(l)}<span class="sep">·</span>{dotcounts(v)}<span class="sep">·</span>{svc}'
             f'<span class="sep">·</span><b>tried</b> {" · ".join(tried)}' + (f'<span class="sep">·</span><b>said it was</b> {client}' if client else ''))
    pill = '<span class="pill open">raw lines ▾</span>' if open_raw else '<span class="pill">raw lines ▸</span>'
    return (f'  <div class="row v k-{k}"><div class="t">{t}</div><div class="kind">{kd}</div><div class="who">{say}<div class="fx">{facts}</div></div>'
            f'<div>{strip(v, rng, 300)}<div class="wh">{rng} ago ─ <span class="nw">now</span></div></div><div class="acts">{pill}{extra if not open_raw else ""}</div></div>\n'
            + (raw_for(v, 'v-raw') if open_raw else ''))


def as_(rng, key):
    body = chrome20('night', True, rng) + '  <div class="main">\n' + head(key)
    body += f'  <div class="colh" style="grid-template-columns: 92px 132px 1fr 300px 110px"><span>last seen</span><span>kind</span><span>who, what, which canaries, how often</span><span style="text-align:right">when · <span class="nw">the right edge is now</span></span><span></span></div>\n'
    for i, v in enumerate(in_range(rng)):
        body += as_row(v, rng, open_raw=(i == 0 and rng == '14 d'))
    if rng == '14 d':
        body += '  <div class="hint">The ten days before yesterday: quiet. Nothing older than the window; change the range above to look further back.</div>\n'
    else:
        body += '  <div class="hint">That is every address since enrolment. The list pages by last seen when there are more than fifty: an <b>older ▸</b> pill appears under the last row.</div>\n'
    return body + foot(key) + '  </div>\n'


# ---------------------------------------------------------------- the way in (shared): the cage page's status strip and rail
def wayin():
    set_width(1520)
    parts, top = trace(NIGHT_HITS)
    y0 = top - 20
    parts.append(axis(BAND[-1]+42, NIGHT_DAY))
    h = BAND[-1] + 62 - y0
    band = f'<svg class="band" viewBox="0 {y0:.0f} 1600 {h:.0f}" aria-hidden="true">' + '\n'.join(parts) + '</svg>'
    body = chrome20('night', False, '14 d')
    body += '  <div class="ring" style="right:142px;top:12px;width:76px;height:26px"></div>\n'
    body += '  <div class="callout" style="right:120px;top:52px">the count is the link: <b>4 visitors</b> opens the list for this range</div>\n'
    body += '  <div class="ring" style="right:2px;top:726px;width:26px;height:76px"></div>\n'
    body += '  <div class="callout" style="right:44px;top:748px">VISITORS on the rail, under the cage and its canaries ▸</div>\n'
    body += '  <div class="main">\n'
    body += '  <div class="grp">the cage · fri 12 sep · <span class="r">1 flagged</span> · 232 hits today</div>\n'
    body += '  <div class="hero"><b class="r">One address is walking the cage.</b></div>\n'
    body += f'  <div class="sub">{NIGHT_SUB}</div>\n'
    body += band + night_tiles()
    body += '  <div class="hint" style="margin-top:22px">Two ways in, both one click, both keeping the range chips as set: the <b>count</b> in the status strip, and <b>VISITORS</b> on the rail. Each event row\'s address on this page is the same row on the visitors page.</div>\n'
    return body + '  </div>\n'


# ---------------------------------------------------------------- assemble
SCENES = [('night', '14 d', '14 d', 'the sweep night, 14 days: four addresses, the sweep opened', 'SCENE 1 · THE SWEEP NIGHT · 14 D · FOUR ADDRESSES'),
          ('ninety', '90 d', '90 d', 'the same night at 90 days: eight addresses, the whole life of the cage', 'SCENE 2 · THE WHOLE LIFE OF THE CAGE · 90 D · EIGHT ADDRESSES'),
          ('quiet', None, 'quiet', 'the quiet day: nothing to list', 'SCENE 3 · THE QUIET DAY · NOTHING TO LIST'),
          ('wayin', None, None, 'the cage page: the two ways in', 'SCENE 4 · THE WAY IN · THE CAGE PAGE\'S COUNT AND RAIL')]

DIRS = [('aq', 'The register · facts in columns', 'direction-aq-register.html',
         {'night': lambda: aq('14 d', '14 d'), 'ninety': lambda: aq('90 d', '90 d'),
          'quiet': lambda: quiet_page('  <div class="colh reg">' + ''.join(f'<span>{c}</span>' for c in REG_COLS) + '</div>\n')}),
        ('ar', 'One address at a time · list and dossier', 'direction-ar-dossier.html',
         {'night': lambda: ar('14 d', '14 d', '203.0.113.42'), 'ninety': lambda: ar('90 d', '90 d', '203.0.113.250'),
          'quiet': lambda: quiet_page('')}),
        ('as', 'The rows, continued · the cage\'s events with their facts', 'direction-as-rows-continued.html',
         {'night': lambda: as_('14 d', '14 d'), 'ninety': lambda: as_('90 d', '90 d'),
          'quiet': lambda: quiet_page('')})]

for letter, name, fname, fns in DIRS:
    scenes = []
    for sid, rng, key, aria, tag in SCENES:
        body = (fns[sid]() if sid != 'wayin' else wayin()) + '  <div class="fold"><span>1000 px · the window\'s bottom edge · the rest scrolls</span></div>\n'
        scenes.append(scene(f'{letter}-{sid}', f'{name}: {aria}', body, f'{letter.upper()} · {name.upper()} · {tag}', 'flow'))
    open(os.path.join(HERE, fname), 'w').write(page(f'Birdcage · round 20 · {letter.upper()} · {name}', scenes).replace(f'<style>{CSS}</style>', f'<style>{CSS20}</style>'))
print('ok')
