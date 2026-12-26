import sys; sys.path.insert(0,'/root/work/scripts'); sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import ranker as K; from ranker import *
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.decomposition import TruncatedSVD
from sklearn.pipeline import make_pipeline
from sklearn.model_selection import cross_val_predict,StratifiedKFold
from sklearn.metrics import f1_score
t=time.time(); C=[body(r)[:6000] for r in R.values() if len(body(r))>100]; tv=TfidfVectorizer(sublinear_tf=True,min_df=2,stop_words='english').fit(C); sv=TruncatedSVD(150,random_state=0).fit(tv.transform(C)); print('LSA fit on',len(C),'docs s',round(time.time()-t,1))
def emb(x): e=sv.transform(tv.transform(x)); return e/(np.linalg.norm(e,axis=1,keepdims=True)+1e-9)
DE=emb([body(R[k])[:6000] for k in S]); of=K.feats; pos={k:i for i,k in enumerate(S)}; F0=list(K.FEAT)
b,_,_=K.run(); K.summ(b,'ranker')
def f2(k,r,cs): e=emb([c[1] for c in cs]); s=e@DE[pos[k]]; return np.c_[of(k,r,cs),s,s-s.max()]
K.feats=f2; K.FEAT=F0+['cos','rel']; o,_,_=K.run(); K.summ(o,'ranker + LSA similarity')
K.feats=lambda k,r,cs: np.c_[emb([c[1] for c in cs])@DE[pos[k]]]; K.FEAT=['cos']; o,_,_=K.run(); K.summ(o,'LSA similarity alone')
MAP=dict(manual='report',newsletter='article',press='press/web',web='press/web',list='dataset/list',dataset='dataset/list',form='dataset/list',agenda='dataset/list',letter='mail/letter',email='mail/letter',book='article')
y=np.array([MAP.get(r[4],r[4]) for r in REF]); T=[body(R[k])[:3000] or 'x' for k in S]; cv=StratifiedKFold(5,shuffle=True,random_state=2); print(collections.Counter(y))
for n,p,X in(('tf-idf + LR',make_pipeline(TfidfVectorizer(sublinear_tf=True,min_df=2),LogisticRegression(C=10,max_iter=3000,class_weight='balanced')),T),('LSA + LR',LogisticRegression(C=10,max_iter=3000,class_weight='balanced'),DE)):
    q=cross_val_predict(p,X,y,cv=cv); print('doc type, %-12s acc %.2f macro-F1 %.2f'%(n,(q==y).mean(),f1_score(y,q,average='macro')))
RULES=[('legal',r'(?i)\bplaintiff|\bdefendant|court of appeals|docket no|cfr ch|memorandum opinion|federal communications commission'),('mail/letter',r'(?m)^\s*(From|To|Subject|Sent):|(?i)\bdear (dr|mr|ms|superint|u\.s|sir)'),('dataset/list',None),('article',r'(?i)\babstract\b|et al\.|journal|university of'),('slides',None)]
def rule(k):
    t=T[pos[k]]; r=R[k]
    if kind(r)=='ppt': return 'slides'
    if kind(r)=='xls': return 'dataset/list'
    if re.search(RULES[0][1],t): return 'legal'
    if re.search(r'(?m)^\s*(From|To|Subject|Sent):',t) or re.search(r'(?i)\bdear (dr|mr|ms|superint|u\.s|sir)',t): return 'mail/letter'
    if sum(c.isdigit() for c in t)/max(1,len(re.sub(r'\s','',t)))>.25: return 'dataset/list'
    if re.search(r'(?i)for (immediate )?release|press release|news release',t) or kind(r)=='html': return 'press/web'
    if re.search(RULES[3][1],t): return 'article'
    return 'report'
q=np.array([rule(k) for k in S]); print('doc type, 8 hand rules acc %.2f macro-F1 %.2f'%((q==y).mean(),f1_score(y,q,average='macro'))); print('majority %.2f'%(max(collections.Counter(y).values())/120))
