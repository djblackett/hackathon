import sys,json,os,time,re,statistics as st,collections,resource,logging
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import numpy as np
from PIL import Image,ExifTags,ImageFilter
import imagehash
Image.MAX_IMAGE_PIXELS=None; logging.disable(logging.CRITICAL)
D='/root/work/corpus/v000/noext/'; I=json.load(open('/root/work/res/images.json'))
G={1,2,6,7,10,18,21,27,33,34,38,45,46,52,53,56,62,67,71,72,81,97,105,111}
ex=collections.Counter(); H=[]; F=[]
t=time.time()
for j,k in enumerate(I,1):
    im=Image.open(D+k); raw=open(D+k,'rb').read(200000)
    e=im.getexif(); sub=e.get_ifd(0x8769) if e else {}
    ex['any exif']+=bool(len(e)); ex['capture date']+=bool(sub.get(0x9003) or e.get(306)); ex['camera']+=bool(e.get(272)); ex['description']+=bool(str(e.get(270) or '').strip()); ex['gps']+=bool(e.get_ifd(0x8825)) if e else 0
    ex['iptc/8bim']+=b'8BIM\x04\x04' in raw; ex['xmp']+=b'http://ns.adobe.com/xap' in raw
    if e.get(270): print('  exif desc',j,str(e.get(270))[:90])
    g=im.convert('RGB'); H.append((j,imagehash.phash(g),imagehash.dhash(g)))
    s=g.resize((128,128)); a=np.asarray(s).astype(int); q=(a//16); u=len({tuple(p) for p in q.reshape(-1,3)}); 
    c=collections.Counter(map(tuple,q.reshape(-1,3))); top=c.most_common(1)[0][1]/16384; white=(a.min(2)>235).mean(); sat=(a.max(2)-a.min(2)).mean()
    ed=np.asarray(s.convert('L').filter(ImageFilter.FIND_EDGES))[2:-2,2:-2]; F.append([u,top,white,sat,(ed>80).mean(),(ed<8).mean()])
print('cheap features + hashes ms/img',round((time.time()-t)*1000/len(I),1)); print(dict(ex))
dup=[(a[0],b[0],a[1]-b[1]) for i,a in enumerate(H) for b in H[i+1:] if a[1]-b[1]<=10]; print('pHash pairs <=10',dup)
from sklearn.linear_model import LogisticRegression
from sklearn.model_selection import cross_val_predict,StratifiedKFold
from sklearn.preprocessing import StandardScaler
from sklearn.pipeline import make_pipeline
y=np.array([j in G for j in range(1,len(I)+1)]); X=np.array(F); X[:,0]=np.log(X[:,0])
p=cross_val_predict(make_pipeline(StandardScaler(),LogisticRegression(class_weight='balanced')),X,y,cv=StratifiedKFold(10,shuffle=True,random_state=1)); print('photo vs graphic, 6 pixel features, 10-fold: acc %.2f  graphics found %.2f  false graphic %.2f  (n graphic %d)'%((p==y).mean(),p[y].mean(),p[~y].mean(),y.sum()))
t=time.time(); from rapidocr import RapidOCR; o=RapidOCR(); print('ocr cold start s',round(time.time()-t,2))
T=[]; out={}
for j,k in enumerate(I,1):
    g=Image.open(D+k).convert('RGB'); g.thumbnail((1600,1600)); t=time.time()
    try: r=o(np.asarray(g)[:,:,::-1]); tx=[(b,s) for b,s in zip(r.txts or [],r.scores or [])]
    except Exception as ee: tx=[]
    T.append(time.time()-t); tx=[b for b,s in tx if s>.8]; out[j]=tx
json.dump(out,open('/root/work/res/ocr.json','w'))
print('ocr s/img median %.2f p95 %.2f'%(st.median(T),sorted(T)[int(.95*len(T))]),'peak RSS MB',resource.getrusage(resource.RUSAGE_SELF).ru_maxrss//1024)
w={j:len(re.findall('[A-Za-z]{3,}',' '.join(x))) for j,x in out.items()}; print('images with >=2 words read',sum(v>=2 for v in w.values()),'>=4',sum(v>=4 for v in w.values()))
for j,x in out.items():
    if w[j]>=2: print(' ',j,' / '.join(x)[:130])
