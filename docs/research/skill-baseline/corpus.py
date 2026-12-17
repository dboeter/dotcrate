import sys,os,glob,re,json
import yaml
d=sys.argv[1]; out=[]
for p in sorted(glob.glob(d+'/*/SKILL.md')):
    t=open(p,encoding='utf-8').read(); m=re.match(r'---\n(.*?)\n---',t,re.S)
    try: f=yaml.safe_load(m.group(1))
    except Exception as e: f={'name':'YAMLERR','description':str(e)}
    out.append(dict(dir=os.path.basename(os.path.dirname(p)),name=f.get('name'),desc=' '.join(str(f.get('description','')).split()),hidden=bool(f.get('disable-model-invocation')),keys=[k for k in f if k not in('name','description')],body=len(t)-m.end(),wtu=f.get('when_to_use')))
json.dump(out,sys.stdout,indent=1)
