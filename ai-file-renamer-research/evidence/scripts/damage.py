# Damage real files in four ways and see what the app and a tolerant reader still get.
import sys,os,json,random,subprocess,collections,zlib,re,shutil
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import pypdfium2 as pdfium, zipfile, io
D='/root/work/corpus/v000/noext/'; m=json.load(open('/root/work/corpus/v000/map.json')); R=json.load(open('/root/work/res/extract.json')); random.seed(5)
O='/root/work/dmg'; shutil.rmtree(O,ignore_errors=True); os.makedirs(O)
P=random.sample([k for k in m if m[k]['ext']=='pdf' and R[k].get('pdfium_chars',0)>200 and m[k]['size']<3e6],60)
def dmg(b,how):
    n=len(b)
    if how=='intact': return b
    if how=='tail 30% lost': return b[:int(n*.7)]
    if how=='tail 60% lost': return b[:int(n*.4)]
    if how=='4 KiB hole in middle': return b[:n//2]+b'\0'*4096+b[n//2+4096:]
def app(p):
    q=subprocess.run(['timeout','10','/root/work/bin/renamer','--explain',p],capture_output=True,text=True,errors='replace'); g=re.search(r'suggested_name: (.*)',q.stdout); return 'fail' if q.returncode else ('unident' if 'unidentified' in g[1] else 'name')
def pdfi(b):
    try: d=pdfium.PdfDocument(b); return len(''.join(d[i].get_textpage().get_text_range() for i in range(min(3,len(d)))).strip())>50
    except Exception: return False
def flate(b):
    s=0
    for g in re.finditer(rb'stream\r?\n',b):
        try: x=zlib.decompressobj().decompress(b[g.end():g.end()+400000],400000)
        except Exception: continue
        s+=len(re.findall(rb'\((?:\\.|[^()\\]){1,}\)\s*(?:Tj|\')|\]\s*TJ',x))
        if s>20: return True
    return False
import fitz; fitz.TOOLS.mupdf_display_errors(False)
def mu(b):
    try: d=fitz.open(stream=b,filetype='pdf'); return len(''.join(d[i].get_text() for i in range(min(3,len(d)))).strip())>50
    except Exception: return False
print('PDF n=60      app: name/unident/fail | pdfium text | mupdf text | raw stream scan finds text operators')
for how in('intact','4 KiB hole in middle','tail 30% lost','tail 60% lost'):
    c=collections.Counter(); a=b2=c3=0
    for k in P:
        b=dmg(open(D+k,'rb').read(),how); p=f'{O}/x'; open(p,'wb').write(b); c[app(p)]+=1; a+=pdfi(b); b2+=mu(b); c3+=flate(b)
    print('%-22s %d/%d/%d | %d | %d | %d'%(how,c['name'],c['unident'],c['fail'],a,b2,c3))
# OOXML: build 20 docx from corpus docs text, truncate
W='<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>%s</w:body></w:document>'
import html as H
docs=[k for k in m if R[k].get('kind')=='doc' and len(R[k].get('text',''))>500][:30]
def mk(k):
    z=io.BytesIO(); f=zipfile.ZipFile(z,'w',zipfile.ZIP_DEFLATED); f.writestr('[Content_Types].xml','<Types/>'); 
    f.writestr('word/document.xml',W%''.join('<w:p><w:r><w:t>%s</w:t></w:r></w:p>'%H.escape(re.sub(r'[\x00-\x1f]','',l)) for l in R[k]['text'].split('\n') if l.strip())); f.writestr('word/media/image1.bin',random.randbytes(20000)); f.writestr('docProps/core.xml','<c/>'); f.close(); return z.getvalue()
def zscan(b):
    i=0
    while (i:=b.find(b'PK\x03\x04',i))>=0:
        import struct
        if i+30>len(b): break
        n,x=struct.unpack_from('<HH',b,i+26); name=b[i+30:i+30+n]; s=i+30+n+x
        if name==b'word/document.xml':
            try: return len(re.sub(rb'<[^>]+>',b' ',zlib.decompressobj(-15).decompress(b[s:])).strip())>50
            except Exception: return False
        i+=4
    return False
print('DOCX n=%d (synthetic containers, real text): app | local-header scan'%len(docs))
for how in('intact','tail 30% lost','tail 60% lost'):
    c=collections.Counter(); z=0
    for k in docs: b=dmg(mk(k),how); open(f'{O}/x','wb').write(b); c[app(f'{O}/x')]+=1; z+=zscan(b)
    print('%-22s %s | %d'%(how,dict(c),z))
