import sys,os,json,time,subprocess,collections,random,hashlib
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import magic,puremagic
from magika import Magika
D='/root/work/corpus/v000/noext/'; m=json.load(open('/root/work/corpus/v000/map.json')); R=json.load(open('/root/work/res/extract.json')); APP=json.load(open('/root/work/res/noext.json'))
# families; truth = govdocs extension, corrected where the bytes plainly say otherwise is NOT done here
FAM=dict(jpg='jpg',jpeg='jpg',ps='ps',html='html',htm='html',txt='text',log='text',unk='?',f='?',java='?',wp='?',dbase3='?')
def truth(k): e=m[k]['ext']; return FAM.get(e,e)
def nm_magic(b):
    s=magic.from_buffer(b,mime=True); d={'application/pdf':'pdf','text/html':'html','image/jpeg':'jpg','image/gif':'gif','image/png':'png','application/postscript':'ps','text/xml':'xml','application/xml':'xml','application/gzip':'gz','text/rtf':'rtf','application/x-shockwave-flash':'swf','text/csv':'csv','application/msword':'doc','application/vnd.ms-powerpoint':'ppt','application/vnd.ms-excel':'xls','application/vnd.ms-office':'ole','application/x-ole-storage':'ole'}
    return d.get(s,'text' if s.startswith('text/') or s in('application/json','message/rfc822') else 'unknown:'+s)
mg=Magika()
def nm_magika(b):
    r=mg.identify_bytes(b); l=r.output.label; d=dict(jpeg='jpg',postscript='ps',gzip='gz'); 
    if l in('txt','txtascii','txtutf8','markdown','eml','python','c','fortran','ini','sql','tsv','javascript','java','yaml','perl','rst','latex','shell','unknown') : return 'text' if l!='unknown' else 'unknown'
    return d.get(l,l)
def nm_app(k): t=APP[k]['type']; return {'image':'img','markdown':'text','email':'text'}.get(t,t) if t else 'unknown'
ks=[k for k in m if truth(k)!='?']; B={k:open(D+k,'rb').read() for k in ks}
def ev(f,tr=lambda b:b):
    ok=0; c=collections.Counter(); t=0
    for k in ks:
        b=tr(B[k]); s=time.perf_counter(); g=f(b); t+=time.perf_counter()-s; T=truth(k)
        if g==T or (g=='ole' and T in('doc','xls','ppt')): ok+=1
        else: c[(T,g)]+=1
    return ok/len(ks),t/len(ks)*1000,c
print('files',len(ks))
ok=sum((nm_app(k)==truth(k)) or (nm_app(k)=='img' and truth(k) in('jpg','gif','png')) for k in ks); print('current app (type family) %.3f'%(ok/len(ks)))
for nme,f in(('libmagic',nm_magic),('magika',nm_magika)):
    for l,tr in(('intact',lambda b:b),('truncated to first 50%',lambda b:b[:len(b)//2]),('first 4 KiB lost',lambda b:b[4096:] or b'\0'),('middle 2 KiB fragment',lambda b:b[len(b)//2:len(b)//2+2048])):
        a,ms,c=ev(f,tr); print('%-9s %-24s acc %.3f  %.2f ms  %s'%(nme,l,a,ms,c.most_common(4)))
# duplicates
h=collections.Counter(hashlib.sha256(open(D+k,'rb').read()).hexdigest() for k in m); print('exact duplicates beyond first copy',sum(v-1 for v in h.values()))
from datasketch import MinHash,MinHashLSH
import re
T={k:(R[k].get('text') or R[k].get('raw') or '')[:20000] for k in m}; lsh=MinHashLSH(threshold=.7,num_perm=128); pairs=0; grp={}
t=time.time(); n=0
for k,s in T.items():
    w=re.findall('[a-z0-9]+',s.lower())
    if len(w)<40: continue
    n+=1; mh=MinHash(128); [mh.update(' '.join(w[i:i+4]).encode()) for i in range(len(w)-3)]
    q=lsh.query(mh); pairs+=bool(q); grp[k]=q
    lsh.insert(k,mh)
print('docs with text',n,'near-duplicate of an earlier file (Jaccard>=.7, 4-word shingles)',pairs,'%.1f s'%(time.time()-t))
for k,q in [x for x in grp.items() if x[1]][:12]: print('  ',m[k]['orig'],'~',m[q[0]]['orig'],APP[k]['name'],'|',APP[q[0]]['name'])
names=collections.Counter(d['name'] for d in APP.values() if d['name'] and 'unidentified' not in d['name']); print('files sharing a name with another',sum(v for v in names.values() if v>1),names.most_common(8))
