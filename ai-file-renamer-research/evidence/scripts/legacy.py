# Minimal legacy Office readers: PPT text atoms, XLS sheet names + shared strings. DOC text comes from LibreOffice.
import sys,json,struct,time,os
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import olefile
D='/root/work/corpus/v000/noext/'; m=json.load(open('/root/work/corpus/v000/map.json')); R=json.load(open('/root/work/res/extract.json'))
def ppt(o):
    b=o.openstream('PowerPoint Document').read(); out=[]; typ=None
    def walk(s,e,depth=0):
        nonlocal typ
        while s+8<=e:
            vi,t,l=struct.unpack_from('<HHI',b,s); s+=8
            if s+l>e: l=e-s
            if vi&0xF==0xF and depth<12: walk(s,s+l,depth+1)
            elif t==3999 and l>=4: typ=struct.unpack_from('<I',b,s)[0]
            elif t==4000: out.append([typ,b[s:s+l].decode('utf-16le','replace')])
            elif t==4008: out.append([typ,b[s:s+l].decode('cp1252','replace')])
            s+=l
    walk(0,len(b)); return out
def xls(o):
    n='Workbook' if o.exists('Workbook') else 'Book'; b=o.openstream(n).read(); s=0; sheets=[]; strs=[]
    while s+4<=len(b):
        t,l=struct.unpack_from('<HH',b,s); d=b[s+4:s+4+l]
        if t==0x85 and l>7:
            c=d[6]; sheets.append(d[8:8+2*c].decode('utf-16le','replace') if d[7]&1 else d[8:8+c].decode('cp1252','replace')) if n=='Workbook' else sheets.append(d[7:7+c].decode('cp1252','replace'))
        if t==0xFC and l>8:
            i=8
            while i+3<=l and len(strs)<60:
                c=struct.unpack_from('<H',d,i)[0]; f=d[i+2]; i+=3; r=e=0
                if f&8: r=struct.unpack_from('<H',d,i)[0]; i+=2
                if f&4: e=struct.unpack_from('<I',d,i)[0]; i+=4
                w=2 if f&1 else 1; strs.append(d[i:i+c*w].decode('utf-16le' if f&1 else 'cp1252','replace')); i+=c*w+4*r+e
        if t==0x0A and sheets and strs: break
        s+=4+l
    return sheets,strs
ok=[0,0,0]; T=time.time()
for k,x in m.items():
    r=R[k]
    if 'streams' not in r: continue
    try:
        o=olefile.OleFileIO(D+k); names={s.split('/')[0] for s in r['streams']}
        if 'PowerPoint Document' in names:
            r['kind']='ppt'; a=ppt(o); r['titles']=[t.replace('\r',' ').strip()[:200] for y,t in a if y in(0,6) and t.strip() and not t.startswith('Click to')][:8]; r['text']='\n'.join(t.replace('\r','\n') for y,t in a if 'Click to edit' not in t)[:4000]; ok[0]+=bool(r['text'].strip())
        elif names&{'Workbook','Book'}:
            r['kind']='xls'; r['sheets'],s=xls(o); r['text']=' | '.join(s)[:4000]; ok[1]+=bool(r['sheets'])
        elif 'WordDocument' in names:
            r['kind']='doc'; r['text']=open('/root/work/lo/'+x['orig'].rsplit('.',1)[0]+'.txt',errors='replace').read()[:8000]; ok[2]+=bool(r['text'].strip())
    except Exception as e: r['leg_err']=repr(e)[:100]
print('ppt/xls/doc with text',ok,'errors',[(R[k]['ext'],R[k]['leg_err']) for k in R if 'leg_err' in R[k]][:10],round(time.time()-T,1),'s')
import collections; print(collections.Counter(r.get('kind') for r in R.values() if 'streams' in r))
json.dump(R,open('/root/work/res/extract.json','w'))
import random; random.seed(3)
for kind in('pdf','doc','ppt','xls'):
    S=[r for r in R.values() if (r.get('kind') or r['ext'])==kind and r.get('meta_title','').strip()]
    print('##',kind,len(S)); 
    for r in random.sample(S,22): print('  T:',r['meta_title'][:90].replace('\n',' '),'|| 1st:',(r.get('titles') or [r.get('text','').strip()[:70]])[0][:70].replace('\n',' / '))
