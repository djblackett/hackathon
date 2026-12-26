import sys,json,re,math,collections,html,time,statistics as st
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import warnings; warnings.filterwarnings('ignore')
R=json.load(open('/root/work/res/extract.json')); S=json.load(open('/root/work/res/sample.json')); APP=json.load(open('/root/work/res/noext.json'))
REF=[l.rstrip('\n').split('|') for l in open('/root/work/labels/refs.tsv')]
def kind(r): return r.get('kind') or r['ext']
STOP=set('a an and are as at be by for from has in is it of on or that the this to was with we i you your our not its into their will have were which been may can shall such any all no if than other these those they but do so he she his her also more most one two per via over under between'.split())
def unent(s): return html.unescape(s)
def htext(raw):
    s=re.sub(r'(?is)<!--.*?-->',' ',raw); s=re.sub(r'(?is)<(script|style|title)[^>]*>.*?</\1>',' ',s); s=re.sub(r'(?i)</?(p|br|div|tr|h\d|li|table|td)[^>]*>','\n',s); return unent(re.sub(r'<[^>]+>',' ',s))
def body(r):
    t=htext(r['raw']) if kind(r)=='html' else (r.get('text') or r.get('raw') or '')
    return t[:20000]
def title(r):
    if kind(r)=='html':
        q=re.search(r'(?is)<title[^>]*>(.*?)</title>',r['raw']); return re.sub(r'\s+',' ',unent(q[1])).strip() if q else ''
    return (r.get('meta_title') or '').strip()
def lines(r): return [re.sub(r'\s+',' ',l).strip() for l in body(r).split('\n') if re.search(r'\w',l)]
def toks(s): return re.findall(r"[a-z0-9]+(?:[-./][a-z0-9]+)*",s.lower())
def slug(s,n=8,cap=60):
    out=[]
    for w in re.findall(r"[a-z0-9]+",s.lower()):
        if len(w)<2 and not w.isdigit() or w in STOP or w in out: continue
        out.append(w)
        if len(out)>=n: break
    while len('-'.join(out))>cap: out.pop()
    return '-'.join(out)
def match(a,b):
    a=a.strip('-');b=b.strip('-')
    if a==b: return True
    n=min(len(a),len(b)); return n>=4 and not a.isdigit() and (a[:max(4,n-2)]==b[:max(4,n-2)]) and abs(len(a)-len(b))<=4
def score(name,ref):
    core=ref[1]
    if core=='N': return None
    nt=re.findall('[a-z0-9]+',(name or '').lower())
    if not nt or 'unidentified' in nt: return (0,0)
    joined='-'.join(nt); groups=[g.split('/') for g in core.split()]
    hit=0
    for g in groups:
        if any(('-' in x and x in joined) or any(match(x,t) for t in nt) for x in g): hit+=1
    ok=[y for g in groups for x in g for y in x.split('-')]+[y for x in ref[2].split() for y in x.split('-')]
    prec=sum(any(match(t,o) for o in ok) for t in nt)/len(nt)
    return hit/len(groups),prec
def good(s): return s and s[0]>=.6 and s[1]>=.4
# --- collection statistics from all 980 files
DOCT={k:set(re.findall('[a-z0-9]{2,}',body(r)[:6000].lower())) for k,r in R.items() if body(r).strip()}
DF=collections.Counter(w for s in DOCT.values() for w in s); N=len(DOCT)
LDF=collections.Counter(l.lower() for r in R.values() for l in set(lines(r)[:60]))
def idf(w): return math.log((N+1)/(DF[w]+1))
def m_app(k,r): return APP[k]['name'].rsplit('.',1)[0] if APP[k]['name'] else ''
def m_meta(k,r): return slug(title(r))
def m_first(k,r): return slug((lines(r) or [''])[0])
def m_tfidf(k,r):
    c=collections.Counter(w for w in re.findall('[a-z][a-z0-9]{2,}',body(r)[:6000].lower()) if w not in STOP); return '-'.join(w for w,_ in sorted(c.items(),key=lambda z:-(1+math.log(z[1]))*idf(z[0]))[:6])
import yake
_k={n:yake.KeywordExtractor(lan='en',n=n,top=10,dedupLim=.6) for n in(3,)}
def phr(ps):
    out=[]
    for p in ps:
        for w in re.findall('[a-z0-9]+',p.lower()):
            if w not in out and w not in STOP: out.append(w)
        if len(out)>=6: break
    return '-'.join(out[:8])
def m_yake(k,r): return phr([p for p,_ in _k[3].extract_keywords(body(r)[:6000])])
def m_rake(k,r):
    ph=[[w for w in p.split()] for p in re.split(r'[^a-z0-9 ]+|\b(?:'+'|'.join(STOP)+r')\b',re.sub(r'[ \t]+',' ',body(r)[:6000].lower()))]; ph=[p for p in ph if 0<len(p)<=4 and not all(w.isdigit() for w in p)]
    f=collections.Counter(w for p in ph for w in p); d=collections.Counter()
    for p in ph:
        for w in p: d[w]+=len(p)
    q=sorted({' '.join(p):sum(d[w]/f[w] for w in p) for p in ph}.items(),key=lambda z:-z[1]); return phr([p for p,_ in q])
def m_textrank(k,r):
    w=[x for x in re.findall('[a-z][a-z0-9]{2,}',body(r)[:6000].lower()) if x not in STOP]; G=collections.defaultdict(collections.Counter)
    for i,a in enumerate(w):
        for b in w[i+1:i+3]:
            if a!=b: G[a][b]+=1; G[b][a]+=1
    s={v:1. for v in G}
    for _ in range(25): s={v:.15+.85*sum(s[u]*c/sum(G[u].values()) for u,c in G[v].items()) for v in G}
    return '-'.join(x for x,_ in sorted(s.items(),key=lambda z:-z[1])[:6])
def fonttitle(r):
    L=[l for l in r.get('lines',[]) if l[0]==0 and re.search(r'[A-Za-z]{3}',l[5])]
    if not L: return ''
    L=[l for l in L if l[2]<l[6]*.75] or L; sz=sorted((l[1] for l in L),reverse=True); 
    for s in sorted(set(sz),reverse=True):
        g=[l for l in L if l[1]>=s-.6]; t=re.sub(r'\s+',' ',' '.join(l[5] for l in g[:5]))
        if len(re.findall('[A-Za-z]{3,}',t))>=2 and LDF[g[0][5].lower()]<=6: return t
    return ''
def m_layout(k,r):
    kd=kind(r)
    if kd=='pdf': return slug(fonttitle(r))
    if kd=='ppt': return slug((r.get('titles') or lines(r) or [''])[0])
    if kd=='html': 
        q=re.search(r'(?is)<h1[^>]*>(.*?)</h1>',r['raw']); return slug(re.sub('<[^>]+>',' ',unent(q[1]))) if q else slug(title(r))
    if kd=='xls': return slug(' '.join(s for s in r.get('sheets',[]) if not re.match(r'(sheet|feuil|tabelle)\s*\d+$',s,re.I)))
    return m_first(k,r)
METHODS=dict(app=m_app,embedded_title=m_meta,first_line=m_first,tfidf_top6=m_tfidf,yake=m_yake,rake=m_rake,textrank=m_textrank,layout_or_structure=m_layout)
def table(M,idx,label):
    print(f'--- {label} (n={len(idx)})'); print('%-22s %6s %6s %6s %6s %8s'%('method','core','prec','good%','none%','ms/doc'))
    for n,f in M.items():
        t=time.time(); sc=[(score(f(S[i],R[S[i]]),REF[i]),f(S[i],R[S[i]])) for i in idx]; ms=(time.time()-t)*500/len(idx)
        sc=[(s,x) for s,x in sc if s is not None]
        print('%-22s %6.2f %6.2f %6.0f %6.0f %8.1f'%(n,st.mean(s[0] for s,_ in sc),st.mean(s[1] for s,_ in sc),100*st.mean(bool(good(s)) for s,_ in sc),100*st.mean(not x or 'unidentified' in x for _,x in sc),ms))
if __name__=='__main__':
    A=list(range(120)); table(METHODS,A,'all'); table(METHODS,[i for i in A if REF[i][3]!='-' and kind(R[S[i]])!='html'],'documents with an embedded title, HTML excluded'); 
    for kd in('pdf','html','txt','doc','ppt'): table(METHODS,[i for i in A if kind(R[S[i]])==kd],kd)
    # calibration of the current app
    b=collections.defaultdict(list)
    for i in A:
        a=APP[S[i]]; s=score(m_app(S[i],R[S[i]]),REF[i])
        if a['status']=='ok' and 'unidentified' not in (a['name'] or ''): b[a['conf']].append(bool(good(s)))
    print('--- app confidence vs measured good'); [print(c,len(v),round(sum(v)/len(v),2)) for c,v in sorted(b.items())]
    v=[x for c,l in b.items() if c>=.75 for x in l]; print('accepted at .75:',len(v),'good',round(sum(v)/len(v),2))
