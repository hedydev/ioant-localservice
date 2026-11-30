// Isolated Chrome headless smoke test: click the actual anonymous History link,
// wait for the browser's native download to finish, verify SHA-256 and clean up.
// Does not access the user's Chrome profile, credentials, or installed apps.
import {spawn} from 'node:child_process';
import {mkdtemp,readFile,rm,stat} from 'node:fs/promises';
import {existsSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {createHash} from 'node:crypto';

const base='http://127.0.0.1:8787';
const records=await (await fetch(base+'/api/projects/ioant-clip/internal-test-records')).json();
const record=records.find(r=>r.lane==='macos-test'&&String(r.build)==='285');
if(!record)throw Error('Clip build 285 is absent');
const job=JSON.parse(await readFile(new URL('../.localservice/builds/'+record.id+'/job.json',import.meta.url),'utf8'));
const chrome='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
if(!existsSync(chrome)||typeof WebSocket!=='function')throw Error('Chrome or Node native WebSocket unavailable');
const dir=await mkdtemp(join(tmpdir(),'ils-anonymous-chrome-'));
const profile=join(dir,'profile');
const chromeProcess=spawn(chrome,['--headless=new','--user-data-dir='+profile,'--remote-debugging-port=0','--remote-debugging-address=127.0.0.1','--no-first-run','--no-default-browser-check','--disable-background-networking','--no-proxy-server','about:blank'],{stdio:'ignore'});
let ws;
const pause=ms=>new Promise(r=>setTimeout(r,ms));
const pending=new Map();
const events=[];
let serial=0;
const sha=b=>createHash('sha256').update(b).digest('hex');
async function wait(fn,ms=15000){
 const end=Date.now()+ms;
 while(Date.now()<end){const result=await fn();if(result)return result;await pause(150);}
 throw Error('Timed out waiting for Chrome download or page');
}
function send(method,params={},sessionId){
 const id=++serial;
 return new Promise((resolve,reject)=>{
  const timeout=setTimeout(()=>{pending.delete(id);reject(Error(method+' timeout'));},10000);
  pending.set(id,{resolve,reject,timeout});
  ws.send(JSON.stringify({id,method,params,...(sessionId?{sessionId}:{})}));
 });
}
try{
 const port=await wait(async()=>{try{return (await readFile(join(profile,'DevToolsActivePort'),'utf8')).split('\n')[0]}catch{return null}});
 const info=await (await fetch('http://127.0.0.1:'+port+'/json/version')).json();
 ws=new WebSocket(info.webSocketDebuggerUrl);
 await new Promise((resolve,reject)=>{ws.addEventListener('open',resolve,{once:true});ws.addEventListener('error',reject,{once:true});});
 ws.addEventListener('message',event=>{
  const msg=JSON.parse(event.data);
  if(msg.id&&pending.has(msg.id)){const p=pending.get(msg.id);pending.delete(msg.id);clearTimeout(p.timeout);if(msg.error)p.reject(Error(msg.error.message));else p.resolve(msg.result);}
  else if(msg.method?.startsWith('Browser.download'))events.push(msg);
 });
 await send('Browser.setDownloadBehavior',{behavior:'allowAndName',downloadPath:dir,eventsEnabled:true});
 const {targetId}=await send('Target.createTarget',{url:'about:blank'});
 const {sessionId}=await send('Target.attachToTarget',{targetId,flatten:true});
 const evaluate=async expression=>(await send('Runtime.evaluate',{expression,returnByValue:true},sessionId)).result.value;
 await send('Page.navigate',{url:base+'/#/projects/ioant-clip/releases'},sessionId);
 const selector='#releases a[data-history-internal-download="'+record.id+'"]';
 const position=await wait(()=>evaluate('(()=>{const a=document.querySelector('+JSON.stringify(selector)+');if(!a)return null; if(localStorage.getItem("ils.admin-token"))throw Error("Not anonymous"); if(a.getAttribute("href")!=='+JSON.stringify(record.download_url)+')return null; a.scrollIntoView({block:"center"});const b=a.getBoundingClientRect();return b.width&&b.height?{x:b.x+b.width/2,y:b.y+b.height/2}:null;})()'));
 if(await evaluate('Boolean(localStorage.getItem("ils.admin-token"))'))throw Error('Unexpected admin token');
 const started=Date.now();
 await send('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,...position},sessionId);
 await send('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,...position},sessionId);
 const began=await wait(()=>events.find(e=>e.method==='Browser.downloadWillBegin'&&e.params.url===base+record.download_url));
 const guid=began.params.guid;
 const done=await wait(()=>events.find(e=>e.method==='Browser.downloadProgress'&&e.params.guid===guid&&['completed','canceled'].includes(e.params.state)),30000);
 if(done.params.state!=='completed')throw Error('Native browser download canceled');
 const file=join(dir,guid);
 const bytes=(await stat(file)).size;
 const digest=sha(await readFile(file));
 if(bytes!==Number(record.size))throw Error('Browser download size mismatch');
 if(job.result.sha256&&digest!==job.result.sha256)throw Error('Browser download SHA256 mismatch');
 console.log('CLIP_CHROME_ANONYMOUS_CLICK_PASS build=285 bytes='+bytes+' seconds='+((Date.now()-started)/1000).toFixed(3)+' sha256='+digest);
}finally{
 if(ws?.readyState===WebSocket.OPEN){try{await send('Browser.close');}catch{}ws.close();}
 if(chromeProcess.exitCode===null)chromeProcess.kill('SIGTERM');
 await pause(500);
 await rm(dir,{recursive:true,force:true});
}
