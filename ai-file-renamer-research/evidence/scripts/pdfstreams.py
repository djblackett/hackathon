import sys,json,random,re,zlib
D='/root/work/corpus/v000/noext/'; m=json.load(open('/root/work/corpus/v000/map.json')); R=json.load(open('/root/work/res/extract.json')); random.seed(5)
P=random.sample([k for k in m if m[k]['ext']=='pdf' and R[k].get('pdfium_chars',0)>200 and m[k]['size']<3e6],60)
def txt(b):
    out=[]
    for g in re.finditer(rb'stream\r?\n',b):
        try: x=zlib.decompressobj().decompress(b[g.end():g.end()+400000],400000)
        except Exception: x=b[g.end():g.end()+20000]
        for a in re.finditer(rb'\[((?:\((?:\\.|[^()\\])*\)|[^\]()])*)\]\s*TJ|\(((?:\\.|[^()\\])*)\)\s*(?:Tj|\')',x):
            if a[1] is not None: out.append(''.join((' ' if float(n or 0)<-180 else '')+s.decode('latin1') for n,s in re.findall(rb'(-?\d*\.?\d*)\s*\(((?:\\.|[^()\\])*)\)',a[1]) if re.match(rb'^-?\d*\.?\d*$',n) and n not in(b'-',b'.',b'-.')))
            else: out.append(a[2].decode('latin1'))
        if len(out)>400: break
    return ' '.join(out)
for l,f in(('intact',1),('tail 30% lost',.7),('tail 60% lost',.4)):
    ok=0; ex=[]
    for k in P:
        b=open(D+k,'rb').read(); s=txt(b[:int(len(b)*f)]); w=re.findall('[a-z]+',s.lower()); g=len(w)>20 and sum(x in('the','of','and','to','in','for','a','is') for x in w)/len(w)>.08; ok+=g; ex.append(s[:90]) if g else 0
    print(l,'readable English text from a raw stream scan:',ok,'of 60'); 
print(*ex[:4],sep='\n')
import zipfile; z=zipfile.ZipFile('/root/work/repo/files/input/sdfjgbfh4644623.docx'); print([ (i.filename,i.header_offset) for i in z.infolist()][:5], 'size', 38378)
