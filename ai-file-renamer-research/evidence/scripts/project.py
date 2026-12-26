import sys; sys.path.insert(0,'/root/work/scripts'); sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import ranker as K; from ranker import *
M=json.load(open('/root/work/corpus/v000/map.json')); IM={'jpg','gif','png'}
c=collections.Counter()
for k,a in APP.items():
    e=M[k]['ext']
    if a['status']=='ok' and a['conf']<.75:
        r=R[k]; c['image: prompt holds only format and size' if e in IM else 'PDF whose text the current library garbled or lost, readable with PDFium' if e=='pdf' and r.get('pdfium_chars',0)>50 else 'PDF with no text layer' if e=='pdf' else 'other: '+e]+=1
print('files auto mode sends to the LLM today:',sum(c.values()),'of',len(APP)); [print('  ',v,x) for x,v in c.most_common()]
_,m,keep=K.run(); t=time.time(); p=[];b=collections.Counter(); byk=collections.defaultdict(list)
for k in APP:
    e=M[k]['ext']; r=R[k]
    if e in IM: continue
    if len(re.sub(r'\s','',body(r)))<40 and not title(r): b['no text']+=1; byk[e].append(0); continue
    cs=cands(k,r)
    if not cs: b['no candidate']+=1; byk[e].append(0); continue
    x=float(m.predict_proba(feats(k,r,cs))[:,1].max()); p.append(x); byk[e].append(x)
print('documents scored',len(p),dict(b),'ms/doc %.1f'%((time.time()-t)*1000/len(p)))
for th in(.5,.6,.7,.8): print('  p>=%.1f: %d (%.0f%% of 980)'%(th,sum(x>=th for x in p),100*sum(x>=th for x in p)/980))
print({k:'%d/%d'%(sum(x>=.6 for x in v),len(v)) for k,v in byk.items()})
