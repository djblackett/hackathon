# Candidate generation + 16-feature logistic ranker, grouped 10-fold cross-validation over the 120 labelled documents.
import sys; sys.path.insert(0,'/root/work/scripts'); sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
from methods import *
import numpy as np
from sklearn.linear_model import LogisticRegression
from sklearn.model_selection import GroupKFold
JUNK=re.compile(r'(?i)^(microsoft (word|powerpoint|excel)|powerpoint presentation|no slide title|slide ?\d|untitled|document\d*$|unknown|draft$|presentation$|memorandum$|newsletter$|title$|folie|\W*$)|\\\\|:\\|\.(docx?|pdf|wpd|txt|p65|indd|pgm|tp|xls|qxd|fm)\b|template')
CONT=re.compile(r'(?i)@|www\.|https?:|phone|fax|\btel\b|suite \d|p\.?o\.? box|\b\d{5}(-\d{4})?\b|\bph\.')
def nwords(s): return len(re.findall('[A-Za-z]{2,}',s))
def cands(k,r):
    L=lines(r)[:45]; out=[]; kd=kind(r); T=title(r)
    if T: out.append(('meta',JUNK.sub('',T) if re.match('(?i)microsoft (word|powerpoint) - ',T) else T,0,0))
    if kd=='pdf':
        ft=fonttitle(r)
        if ft: out.append(('font',ft,0,1))
    if kd=='ppt':
        for i,t in enumerate(r.get('titles',[])[:3]): out.append(('slide',t,i,1 if i==0 else 0))
    if kd=='html':
        for q in re.findall(r'(?is)<h[12][^>]*>(.*?)</h[12]>',r['raw'])[:3]: out.append(('h',re.sub(r'\s+',' ',re.sub('<[^>]+>',' ',unent(q))).strip(),0,1))
    for i,l in enumerate(L):
        q=re.match(r'(?i)\s*(subject|re|title|project title|in re)\s*[:.]\s*(.{6,200})',l)
        if q: out.append(('field',q[2]+(' '+L[i+1] if i+1<len(L) and len(q[2])>50 else ''),i,1))
        out.append(('line',l[:200],i,0))
        if i+1<len(L) and len(l)<90: out.append(('pair',(l+' '+L[i+1])[:200],i,0))
        if i+2<len(L) and len(l)<60 and len(L[i+1])<60: out.append(('triple',' '.join(L[i:i+3])[:200],i,0))
    seen=set(); res=[]
    for c in out:
        s=slug(c[1])
        if s and (c[0],s) not in seen and re.search('[a-z]{3}',s): seen.add((c[0],s)); res.append(c)
    return res
FEAT=['meta','meta_corrob','meta_junk','font','slide/h','field','pos','specificity','recurrence','line_df','contact','nwords_ok','too_short','caps','digits','comma_people','coverage_top']
def feats(k,r,cs):
    B=body(r)[:12000].lower(); tf=collections.Counter(re.findall('[a-z0-9]{2,}',B)); cw=[w for w in tf if w not in STOP and re.search('[a-z]{3}',w)]
    top=set(sorted(cw,key=lambda w:-(1+math.log(tf[w]))*idf(w))[:12]); X=[]
    for src,t,pos,flag in cs:
        w=[x for x in re.findall('[a-z0-9]{2,}',t.lower()) if x not in STOP]; a=[x for x in w if re.search('[a-z]{3}',x)] or ['zz']
        cor=st.mean(x in tf for x in a); X.append([src=='meta',(src=='meta')*cor,(src=='meta')*bool(JUNK.search(t)),src=='font',src in('slide','h') and flag,src=='field',math.log1p(pos)/4,
          min(1,st.mean(idf(x) for x in a)/6),st.mean(tf[x]>=(2 if src!='meta' else 1) for x in a),min(1,math.log1p(max(0,LDF[t.lower()]-1))/3),bool(CONT.search(t)),3<=len(w)<=16,len(w)<2,
          t.upper()==t and nwords(t)>=2,sum(c.isdigit() for c in t)/max(1,len(t)),bool(re.search(r',\s*(ph\.?d|m\.?d|jr)|(\b[A-Z]\. ?[A-Z][a-z]+.*,){2}',t)),len(top&set(w))/max(3,min(6,len(a)))])
    return np.array(X,float)
def run(drop=()):
    keep=[i for i,f in enumerate(FEAT) if f not in drop]; D=[]
    for i in range(120):
        if REF[i][1]=='N': continue
        k=S[i]; r=R[k]; cs=cands(k,r) or [('none','unidentified',0,0)]; X=feats(k,r,cs)[:,keep]; q=[score(slug(c[1]),REF[i]) for c in cs]; D.append((i,cs,X,np.array([bool(good(s)) for s in q]),q))
    g=np.concatenate([[n]*len(d[1]) for n,d in enumerate(D)]); X=np.vstack([d[2] for d in D]); y=np.concatenate([d[3] for d in D]); out=[None]*len(D)
    for tr,te in GroupKFold(10).split(X,y,g):
        m=LogisticRegression(C=1.,max_iter=2000,class_weight=None).fit(X[tr],y[tr])
        for n in set(g[te]): d=D[n]; p=m.predict_proba(d[2])[:,1]; j=int(p.argmax()); out[n]=(d[0],d[1][j],float(p[j]),bool(d[3][j]),d[4][j],bool(d[3].any()))
    return out,LogisticRegression(C=1.,max_iter=2000).fit(X,y),keep
def summ(o,l): print('%-34s good %.0f%%  core %.2f prec %.2f'%(l,100*st.mean(x[3] for x in o),st.mean(x[4][0] for x in o),st.mean(x[4][1] for x in o)))
if __name__=='__main__':
    o,m,keep=run(); summ(o,'ranker, 10-fold CV (n=%d)'%len(o)); print('oracle: a good candidate exists for %.0f%%'%(100*st.mean(x[5] for x in o)))
    summ([x for x in o if REF[x[0]][3]!='-' and kind(R[S[x[0]]])!='html'],'  embedded title, not HTML')
    for kd in('pdf','html','txt','doc','ppt','xls'): summ([x for x in o if kind(R[S[x[0]]])==kd],'  '+kd)
    for drop,l in((('line_df','specificity','coverage_top'),'without collection statistics'),(('meta','meta_corrob','meta_junk'),'without metadata features'),(('font','slide/h','field'),'without structure features'),(('recurrence','coverage_top'),'without recurrence')): summ(run(drop)[0],l)
    print('weights',{FEAT[i]:round(float(w),2) for i,w in zip(keep,m.coef_[0])},'b',round(float(m.intercept_[0]),2))
    o.sort(key=lambda x:-x[2]); print('risk-coverage (accept the most confident first)')
    for c in(.1,.2,.3,.4,.5,.6,.7,.8,1.): n=round(c*len(o)); print('  coverage %3d%%  good %3.0f%%  threshold %.2f'%(100*c,100*st.mean(x[3] for x in o[:n]),o[n-1][2]))
    print('calibration'); 
    for a,b in((0,.2),(.2,.4),(.4,.6),(.6,.8),(.8,1.01)):
        z=[x for x in o if a<=x[2]<b]; 
        if z: print('  %.1f-%.1f n=%d mean p %.2f good %.2f'%(a,b,len(z),st.mean(x[2] for x in z),st.mean(x[3] for x in z)))
    print('Brier ranker',round(st.mean((x[2]-x[3])**2 for x in o),3))
    for x in sorted(o)[:120:3]: print(x[0]+1,kind(R[S[x[0]]]),round(x[2],2),'OK ' if x[3] else '-- ',x[1][0],slug(x[1][1]))
    json.dump([[x[0],x[1][0],slug(x[1][1]),x[2],x[3]] for x in o],open('/root/work/res/ranker.json','w'))
