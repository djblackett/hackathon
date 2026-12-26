import json,re,os,sys,collections
m=json.load(open(sys.argv[1])); res=sys.argv[2]
def load(v):
    R={}
    for k,x in m.items():
        fn=k+('.'+x['orig'].split('.')[-1] if v=='ext' else '')
        t=open(f'{res}/{v}/{fn}.out',errors='replace').read()
        g=lambda p:(re.search(p,t,re.M) or [None,None])[1]
        rc=int(g(r'^rc: (\d+)')); d=dict(ext=x['ext'],rc=rc,ms=int(g(r'^ms: (\d+)')),type=g(r'^detected_type: (.*)'),name=g(r'^suggested_name: (.*)'),conf=float(g(r'^confidence: (.*)') or -1),ev=g(r'^evidence: (.*)'))
        d['status']='ok' if rc==0 else 'timeout' if rc==124 else 'panic' if 'panic:' in t or 'fatal error' in t else 'noextractor' if 'no extractor' in t else 'error'
        d['err']=t[:300] if rc else None
        R[k]=d
    return R
if __name__=='__main__':
    for v in('ext','noext'):
        R=load(v); print('=====',v)
        c=collections.Counter(d['status'] for d in R.values()); print(dict(c))
        by=collections.defaultdict(collections.Counter)
        for d in R.values():
            b=d['status'] if d['status']!='ok' else ('ok>=.75' if d['conf']>=.75 else 'ok<.75' if d['conf']>.1 else 'unidentified')
            by[d['ext']][b]+=1
        cols=['ok>=.75','ok<.75','unidentified','noextractor','error','panic','timeout']; print('%-8s'%'ext',*['%12s'%c for c in cols])
        tot=collections.Counter()
        for e,c in sorted(by.items(),key=lambda z:-sum(z[1].values())): print('%-8s'%e[:8],*['%12d'%c[x] for x in cols]); tot+=c
        print('%-8s'%'TOTAL',*['%12d'%tot[x] for x in cols])
        print('slow:',sorted((d['ms'] for d in R.values()),reverse=True)[:8],'median',sorted(d['ms'] for d in R.values())[len(R)//2])
        print(collections.Counter((d['err'] or '').split('\n')[0].split(' ',2)[-1][:70] for d in R.values() if d['status'] in('error','panic')).most_common(12))
        json.dump(R,open(f'{res}/{v}.json','w'))
