import sys,json,collections
sys.path.insert(0,'/root/work/venv/lib/python3.13/site-packages')
import pypdfium2 as P
m=json.load(open('/root/work/corpus/v001/map.json')); A=json.load(open('/root/work/res1/noext.json')); D='/root/work/corpus/v001/noext/'
L=[k for k in m if A[k]['status']=='ok' and A[k]['conf']<.75]; im=sum(m[k]['ext'] in('jpg','gif','png') for k in L); pd=[k for k in m if m[k]['ext']=='pdf']; ok={}
for k in pd:
    try: d=P.PdfDocument(D+k); ok[k]=len(''.join(d[i].get_textpage().get_text_range() for i in range(min(3,len(d)))).strip())>50
    except Exception: ok[k]=False
print('auto mode LLM calls',len(L),'images',im,'pdf readable by pdfium',sum(ok.get(k,False) for k in L)); print('pdf',len(pd),'pdfium text',sum(ok.values()),'app named',sum(A[k]['status']=='ok' and A[k]['conf']>.1 for k in pd),'app failed',sum(A[k]['status'] in('error','timeout','panic') for k in pd))
