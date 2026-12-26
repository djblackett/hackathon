import json,random,re,html
R=json.load(open('/root/work/res/extract.json')); random.seed(20261226)
def kind(r): return r.get('kind') or r['ext']
def txt(r):
    if kind(r)=='html':
        s=re.sub(r'(?is)<(script|style)[^>]*>.*?</\1>',' ',r.get('raw','')); s=re.sub(r'(?i)</?(p|br|div|tr|h\d|li|table|title)[^>]*>','\n',s); s=re.sub(r'<[^>]+>',' ',s); return html.unescape(s)
    return r.get('text') or r.get('raw') or ''
quota=dict(pdf=40,html=22,txt=22,doc=18,ppt=12,xls=6); S=[]
for k,n in quota.items():
    P=sorted(i for i,r in R.items() if kind(r)==k and len(re.sub(r'\s','',txt(r)))>80); S+=random.sample(P,n)
json.dump(S,open('/root/work/res/sample.json','w'))
def show(a,b):
    for n,i in enumerate(S[a:b],a+1):
        r=R[i]; t=re.sub(r'[ \t\xa0]+',' ',txt(r)); t=re.sub(r'\s*\n\s*',' / ',t).strip()
        T=r.get('meta_title','')
        if kind(r)=='html': q=re.search(r'(?is)<title[^>]*>(.*?)</title>',r['raw']); T=re.sub(r'\s+',' ',q[1]).strip() if q else ''
        x=' [slides] '+' ; '.join(r.get('titles',[])[:3]) if kind(r)=='ppt' else ' [sheets] '+' ; '.join(r.get('sheets',[])[:4]) if kind(r)=='xls' else ''
        print(f"{n} {kind(r)} T«{T[:90]}»{x[:160]} | {t[:330]}")
import sys; show(int(sys.argv[1]),int(sys.argv[2]))
