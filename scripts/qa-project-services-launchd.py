#!/usr/bin/env python3
"""Manual macOS integration test. Pass the absolute candidate ILS binary; uses only a unique disposable LaunchAgent."""
import hashlib,json,os,pathlib,plistlib,socket,subprocess,sys,tempfile,time,urllib.request,uuid
binary=pathlib.Path(sys.argv[1]).resolve(strict=True)
with tempfile.TemporaryDirectory(prefix='ils-qa-service-') as folder:
 root=pathlib.Path(folder);empty=root/'empty';empty.mkdir()
 def free_port():
  with socket.socket() as s:
   s.bind(('127.0.0.1',0));return s.getsockname()[1]
 port=free_port();apiport=free_port();label='com.ioant.qa.service-fixture-'+uuid.uuid4().hex[:12]
 plist=pathlib.Path.home()/'Library/LaunchAgents'/(label+'.plist');domain='gui/'+str(os.getuid())
 assert not plist.exists()
 assert subprocess.run(['/bin/launchctl','print',domain+'/'+label],capture_output=True).returncode!=0
 plist.write_bytes(plistlib.dumps({'Label':label,'ProgramArguments':[sys.executable,'-m','http.server',str(port),'--bind','127.0.0.1','--directory',str(empty)],'RunAtLoad':False,'KeepAlive':False}));plist.chmod(0o600)
 (root/'state.json').write_text(json.dumps({'projects':[{'id':'fixture','name':'Fixture','created_at':'2026-12-24T00:00:00Z'}],'releases':[]}))
 reg={'version':1,'services':[{'id':'qa-agent','project_id':'fixture','name':'Disposable Service','kind':'launchd','label':label,'allow_control':True,'plist_sha256':hashlib.sha256(plist.read_bytes()).hexdigest(),'ports':[port]}]}
 (root/'project-services.json').write_text(json.dumps(reg));(root/'project-services.json').chmod(0o600)
 out=open(root/'candidate.log','w');app=subprocess.Popen([str(binary),'-listen','127.0.0.1:'+str(apiport),'-data',str(root)],stdout=out,stderr=out)
 base='http://127.0.0.1:'+str(apiport)
 try:
  for _ in range(30):
   try:urllib.request.urlopen(base+'/api/health',timeout=1).close();break
   except Exception:time.sleep(.2)
  token=(root/'admin-token').read_text().strip()
  def a(path,body=None):
   q=urllib.request.Request(base+path,data=None if body is None else json.dumps(body).encode(),headers={'Authorization':'Bearer '+token,'Content-Type':'application/json'},method='GET' if body is None else 'POST')
   with urllib.request.urlopen(q,timeout=38) as r:return json.load(r)
  def view():return a('/api/project-services')['projects'][0]['services'][0]
  v=view();assert v['status']=='stopped' and 'start' in v['actions']
  for action in ['start','restart','stop']:
   old=view();t=time.monotonic()
   result=a('/api/projects/fixture/services/qa-agent/control',{'action':action,'expected_revision':old['revision']})
   sv=result['service'];print(action,'verified',result['verified'],'status',sv['status'],'pid',sv.get('pid'),'elapsed',round(time.monotonic()-t,2),flush=True)
   assert result['verified'] is True,result.get('message')
   if action=='restart':assert sv['pid']!=old['pid']
  assert view()['status']=='stopped'
  print('Actual disposable service start/restart/stop PASS',flush=True)
 finally:
  subprocess.run(['/bin/launchctl','bootout',domain+'/'+label],capture_output=True)
  plist.unlink(missing_ok=True)
  app.terminate()
  try:app.wait(timeout=5)
  except subprocess.TimeoutExpired:app.kill();app.wait()
  out.close()
