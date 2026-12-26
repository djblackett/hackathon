# text + layout + embedded metadata for every document in the corpus slice
import sys,os,json,time,re,multiprocessing as mp,subprocess,glob
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import fitz,pypdfium2 as pdfium,olefile
fitz.TOOLS.mupdf_display_errors(False)
D='/root/work/corpus/v000/noext/'
m=json.load(open('/root/work/corpus/v000/map.json'))
def pdf(p):
    r={}
    t=time.time()
    try:
        d=fitz.open(p,filetype='pdf'); r['meta_title']=(d.metadata or {}).get('title') or ''; r['producer']=(d.metadata or {}).get('creator') or ''; r['pages']=len(d)
        sp=[]
        for pg in range(min(3,len(d))):
            for b in d[pg].get_text('dict')['blocks']:
                for l in b.get('lines',[]):
                    s=''.join(x['text'] for x in l['spans']).strip()
                    if s: sp.append([pg,round(max(x['size'] for x in l['spans']),1),round(l['bbox'][1]),round(l['bbox'][0]),int(any(x['flags']&16 for x in l['spans'])),s[:300],round(d[pg].rect.height)])
        r['lines']=sp; r['text']='\n'.join(x[5] for x in sp)
    except Exception as e: r['mupdf_err']=str(e)[:100]
    r['mupdf_ms']=round((time.time()-t)*1000,1); t=time.time()
    try:
        d=pdfium.PdfDocument(p); tx='\n'.join(d[i].get_textpage().get_text_range() for i in range(min(3,len(d)))); r['pdfium_chars']=len(tx.strip()); r['pdfium_title']=d.get_metadata_dict().get('Title','')
    except Exception as e: r['pdfium_err']=str(e)[:100]
    r['pdfium_ms']=round((time.time()-t)*1000,1); t=time.time()
    try:
        q=subprocess.run(['pdftotext','-l','3',p,'-'],capture_output=True,timeout=20); r['poppler_chars']=len(q.stdout.decode('utf8','replace').strip()); r['poppler_rc']=q.returncode
    except Exception as e: r['poppler_err']=str(e)[:60]
    r['poppler_ms']=round((time.time()-t)*1000,1)
    return r
def ole(p):
    r={}
    try:
        o=olefile.OleFileIO(p); md=o.get_metadata()
        f=lambda v:(v.decode('cp1252','replace') if isinstance(v,bytes) else str(v or '')).strip('\0 ')
        r=dict(meta_title=f(md.title),subject=f(md.subject),author=f(md.author),company=f(md.company),streams=['/'.join(x) for x in o.listdir()][:40])
    except Exception as e: r['ole_err']=str(e)[:100]
    return r
def one(k):
    e=m[k]['ext']; p=D+k; h=open(p,'rb').read(8); r={}
    if h[:5]==b'%PDF-' or e=='pdf': r=pdf(p)
    elif h==bytes.fromhex('D0CF11E0A1B11AE1'): r=ole(p)
    elif e in('txt','html','log','xml','csv','unk','ps','rtf','java','f'):
        b=open(p,'rb').read(400000)
        try: s=b.decode('utf8'); enc='utf8'
        except UnicodeDecodeError: s=b.decode('cp1252','replace'); enc='cp1252?'
        r=dict(raw=s,enc=enc)
    r['ext']=e; return k,r
if __name__=='__main__':
    with mp.Pool(4) as P: R=dict(P.imap_unordered(one,list(m),chunksize=8))
    json.dump(R,open('/root/work/res/extract.json','w'))
    pd=[r for r in R.values() if r['ext']=='pdf']
    print('pdf',len(pd),'mupdf err',sum('mupdf_err' in r for r in pd),'pdfium err',sum('pdfium_err' in r for r in pd),'poppler rc!=0',sum(r.get('poppler_rc')!=0 for r in pd))
    for w in('pdfium_chars','poppler_chars'): print(w,'>50:',sum(r.get(w,0)>50 for r in pd))
    print('mupdf >50:',sum(len(r.get('text',''))>50 for r in pd))
    for w in('mupdf_ms','pdfium_ms','poppler_ms'): v=sorted(r[w] for r in pd); print(w,'median',v[len(v)//2],'p95',v[int(len(v)*.95)],'max',v[-1])
    print('pdf with meta title',sum(bool(r.get('meta_title','').strip()) for r in pd))
    ol=[r for r in R.values() if 'streams' in r or 'ole_err' in r]; print('ole',len(ol),'err',sum('ole_err' in r for r in ol),'with title',sum(bool(r.get('meta_title')) for r in ol))
