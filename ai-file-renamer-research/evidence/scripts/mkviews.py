import os,sys,hashlib,json
src=sys.argv[1]; out=sys.argv[2]
a=os.path.join(out,'ext'); b=os.path.join(out,'noext'); os.makedirs(a,exist_ok=True); os.makedirs(b,exist_ok=True)
m={}
for r,_,fs in os.walk(src):
    for f in fs:
        p=os.path.join(r,f); stem,ext=os.path.splitext(f)
        if not ext: continue
        rnd='f'+hashlib.md5(('s'+stem).encode()).hexdigest()[:12]
        for d,n in((a,rnd+ext),(b,rnd)):
            t=os.path.join(d,n)
            if not os.path.exists(t): os.link(p,t)
        m[rnd]={'orig':f,'ext':ext[1:].lower(),'size':os.path.getsize(p)}
json.dump(m,open(os.path.join(out,'map.json'),'w'))
print(len(m))
