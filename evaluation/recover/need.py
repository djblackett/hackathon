"""Counts whether rebuilt containers (M7d) could add something to M7a to M7c.

    python3 -P evaluation/recover/need.py        # after measure.py and export.py for held

For Office files: are all parts whole that a program needs to open one? It does
not test whether a program really opens the result. For PDF files: what do
Poppler and qpdf already read from the damaged file?
"""

import json,hashlib,subprocess,re
from collections import Counter,defaultdict
from concurrent.futures import ThreadPoolExecutor
W='.m3-recover/'
h=lambda k,how:"f"+hashlib.sha256(f"{k} {how}".encode()).hexdigest()[:10]
rows=json.load(open(W+'office-held-rows.json')); o={h((r['record'],r['kind']),r['how']):r for r in rows}
rep=json.load(open(W+'export-office-held/recover-report.json')); by={s['path'].split('/')[-1]:s for s in rep['sources']}
need={'docx':['[Content_Types].xml','_rels/.rels','word/document.xml'],'xlsx':['[Content_Types].xml','_rels/.rels','xl/workbook.xml','xl/_rels/workbook.xml.rels'],'pptx':['[Content_Types].xml','_rels/.rels','ppt/presentation.xml','ppt/_rels/presentation.xml.rels'],'odt':['content.xml','META-INF/manifest.xml'],'ods':['content.xml','META-INF/manifest.xml'],'odp':['content.xml','META-INF/manifest.xml']}
c=defaultdict(Counter)
for n,r in o.items():
    if r['how'] in('intact','saved twice, no index') or r['kind']=='zip': continue
    c[r['how']]['files']+=1
    s=by.get(n)
    if not s: c[r['how']]['not searched']+=1; continue
    have={a.get('part') for a in s['artifacts']}
    core=all(x in have for x in need[r['kind']])
    lost=sum(l['count'] for l in s.get('left',[]) if 'empty' not in l['why'] and 'inside' not in l['why'])
    c[r['how']]['core parts whole']+=core
    c[r['how']]['core whole, no broken entry']+=core and not lost
rows=json.load(open(W+'pdf-held-rows.json'))
def f(r):
    p=W+'pdf-held/'+h(r['record'],r['how'])
    t=subprocess.run(['pdftotext','-q',p,'-'],capture_output=True).stdout
    q=subprocess.run(['qpdf','--warning-exit-0','--show-npages',p],capture_output=True)
    return r['how'],len(re.findall(rb'[A-Za-z]',t))>200,q.returncode==0 and q.stdout.strip() not in(b'',b'0'),r['lines']>0
d=defaultdict(Counter)
with ThreadPoolExecutor(12) as pool:
    for how,t,q,l in pool.map(f,[r for r in rows if not r['encrypted'] and r['readable']]): d[how].update({'files':1,'poppler reads text':t,'qpdf finds pages':q})
print(json.dumps({'office':c,'pdf':d},indent=1))
