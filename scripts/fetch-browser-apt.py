#!/usr/bin/env python3
# Source-owned finite recipe, adopted from this task operator preparation.
from pathlib import Path
import subprocess,os,json,hashlib,lzma,gzip,re,datetime,concurrent.futures,threading
from contextlib import contextmanager
import argparse
parser=argparse.ArgumentParser(description='Fetch only finite signed public Noble NSS acceptance dependencies')
parser.add_argument('--directory',required=True)
parser.add_argument('--task',required=True)
args=parser.parse_args()
arch={'x86_64':'amd64','aarch64':'arm64'}.get(os.uname().machine)
if not arch or os.uname().sysname!='Linux':
 raise SystemExit('native linux/amd64 or linux/arm64 required')
image={'amd64':'cf0daee9b994042e011bc29f20cdff1a9f682a039b43fcd738f7d8a9d3bcd9d6',
       'arm64':'824f1a789072e648c62541c2cfa4479c4061a290d5c27766d67dc1dcbc19b321'}[arch]
origins=[('noble-updates','https://archive.ubuntu.com/ubuntu'),('noble-security','https://security.ubuntu.com/ubuntu')]
if arch=='arm64':
 origins=[(suite,'https://ports.ubuntu.com/ubuntu-ports') for suite,_ in origins]
index_dir='main/binary-'+arch+'/'
root=Path(args.directory).absolute();assert root.is_dir() and not root.is_symlink()
bundle=root/'bundle';bundle.mkdir(mode=0o700,exist_ok=False)
for name in ['metadata','packages','proof']: (bundle/name).mkdir(mode=0o700,exist_ok=True)
gpg_home=root/'gpg-home';gpg_home.mkdir(mode=0o700,exist_ok=True)
env=os.environ.copy()
for k in ['HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','http_proxy','https_proxy','all_proxy']:env.pop(k,None)
env['NO_PROXY']='*';env['no_proxy']='*'
# stdout is a bounded progress stream consumed even on a nonzero exit.
output_lock=threading.Lock()
@contextmanager
def stage(suite,phase):
 event={'source':suite.removeprefix('noble-'),'phase':phase,'status':'failed'}
 try:
  yield event
  event['status']='passed'
 finally:
  with output_lock: print(json.dumps(event),flush=True)

class IndexNotFound(RuntimeError):
 pass

def fetch(suite,phase,url,path,max_size):
 part=path.with_suffix(path.suffix+'.partial')
 with stage(suite,phase) as event:
  # Index status must come from this exact URL, never a redirect or curlrc.
  is_index=phase in ('index','index-named')
  options=['-q','--proto','=https'] if is_index else ['--location']
  result=subprocess.run(['curl',*options,'--fail','--silent','--show-error','--retry','0','--connect-timeout','10','--max-time','60','--max-filesize',str(max_size),'--write-out','%{http_code}',url,'-o',str(part)],env=env,capture_output=True)
  event['curlExit']=result.returncode
  event['httpStatus']=int(result.stdout) if re.fullmatch(rb'[1-5][0-9]{2}',result.stdout) else None
  (root/(suite+'.'+phase+'.download.log')).write_bytes(result.stderr)
  if phase=='index' and result.returncode==22 and event['httpStatus']==404: raise IndexNotFound()
  if result.returncode or (is_index and event['httpStatus']!=200): raise RuntimeError('official download failed: '+path.name+' exit'+str(result.returncode))
  assert part.stat().st_size<=max_size;part.replace(path);path.chmod(0o600)
  return hashlib.sha256(path.read_bytes()).hexdigest()
def metadata(suite,origin):
 dest=bundle/'metadata'/suite;dest.mkdir(mode=0o700,exist_ok=True)
 inrelease=dest/'InRelease';fetch(suite,'release',origin+'/dists/'+suite+'/InRelease',inrelease,1024*1024)
 with stage(suite,'signature'):
  release=dest/'Release'
  r=subprocess.run(['gpgv','--homedir',str(gpg_home),'--status-fd','1','--keyring',str(root/'ubuntu-archive-keyring.gpg'),'--output',str(release),str(inrelease)],capture_output=True)
  (dest/'signature-status.txt').write_bytes(r.stdout);(root/(suite+'.signature.log')).write_bytes(r.stderr)
  if r.returncode or b'[GNUPG:] VALIDSIG ' not in r.stdout: raise RuntimeError('signature rejected '+suite)
 with stage(suite,'index-metadata'):
  entries={};inside=False
  for line in release.read_text().splitlines():
   if line=='SHA256:':inside=True;continue
   if inside:
    if not line.startswith(' '):break
    parts=line.split()
    if len(parts)==3:entries[parts[2]]={'sha256':parts[0],'size':int(parts[1])}
  name=next(x for x in [index_dir+'Packages.xz',index_dir+'Packages.gz'] if x in entries)
  expected=entries[name];assert expected['size']<10*1024**2
  if not re.fullmatch('[0-9a-f]{64}',expected['sha256']): raise ValueError('invalid signed index digest')
 index=dest/Path(name).name
 prefix=origin+'/dists/'+suite+'/'
 try:
  actual=fetch(suite,'index',prefix+index_dir+'by-hash/SHA256/'+expected['sha256'],index,10*1024**2)
 except IndexNotFound:
  # One alternate address for the same signed bytes. Never refresh Release.
  actual=fetch(suite,'index-named',prefix+name,index,10*1024**2)
 with stage(suite,'index-verify'):
  assert actual==expected['sha256'] and index.stat().st_size==expected['size']
  data=lzma.decompress(index.read_bytes()) if name.endswith('.xz') else gzip.decompress(index.read_bytes())
  assert len(data)<100*1024**2
  plain=entries[index_dir+'Packages'];assert len(data)==plain['size'] and hashlib.sha256(data).hexdigest()==plain['sha256']
  packages={}
  for block in data.decode().split('\n\n'):
   fields={}
   for line in block.splitlines():
    if line and not line[0].isspace() and ': ' in line:
     k,v=line.split(': ',1);fields[k]=v
   if fields.get('Package') in ['libnss3-tools','libnss3','util-linux']:
    packages[fields['Package']]={k:fields.get(k) for k in ['Package','Version','Architecture','Filename','Size','SHA256','Depends']}
 return {'suite':suite,'origin':origin,'inReleaseSHA256':hashlib.sha256(inrelease.read_bytes()).hexdigest(),'signedIndex':expected,'uncompressedIndex':plain,'packages':packages}
with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
 futures=[pool.submit(metadata,*row) for row in origins]
 metas=[f.result() for f in futures]
chosen={}
for m in metas:
 for name,p in m['packages'].items():
  old=chosen.get(name)
  if old is None or subprocess.run(['dpkg','--compare-versions',p['Version'],'gt',old['package']['Version']]).returncode==0:chosen[name]={'package':p,'origin':m['origin'],'suite':m['suite']}
proof={'format':'starter-task-public-apt-bundle/v1','task':args.task,'createdAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'baseImage':'mcr.microsoft.com/playwright@sha256:'+image,'keyringSHA256':hashlib.sha256((root/'ubuntu-archive-keyring.gpg').read_bytes()).hexdigest(),'metadata':metas,'packages':[]}
for name in ['libnss3','libnss3-tools']:
 with stage(chosen.get(name,{}).get('suite','unknown'),name+'-pin'):
  p=chosen[name]['package']
  assert p['Version']=='2:3.98-1ubuntu0.3'
  assert p['Architecture']==arch and p['Filename'].startswith('pool/main/n/nss/')
for name in ['libnss3','libnss3-tools']:
 item=chosen[name];p=item['package']
 file=bundle/'packages'/Path(p['Filename']).name
 actual=fetch(item['suite'],name,item['origin']+'/'+p['Filename'],file,10*1024**2)
 with stage(item['suite'],name+'-verify'):
  assert actual==p['SHA256'] and file.stat().st_size==int(p['Size'])
 proof['packages'].append({**item,'localPath':'packages/'+file.name,'verifiedSHA256':actual})
(bundle/'ubuntu-archive-keyring.gpg').write_bytes((root/'ubuntu-archive-keyring.gpg').read_bytes())
p=bundle/'manifest.json';p.write_text(json.dumps(proof,indent=2)+'\n');p.chmod(0o600)
