import {$,state,api,escapeHTML,notice,needAdmin,confirmAction} from './core.js';

let snapshot=null;
let refreshing=false;
let pending=false;
const labels={
 running:'运行中',loaded:'已加载 · 暂无进程',stopped:'已停止',observed:'仅端口观察',unknown:'状态待核实',
 listener_verified:'监听已核实',reachable_unverified:'端口可达 · 归属未核实',unreachable:'端口不可达',
 not_configured:'未配置端口',unverified:'健康待核实',owned_listener:'已核实监听',owned_listener_unreachable:'已绑定 · 不可达',listener_unverified:'监听归属待核实',verified:'LaunchAgent 已核实',process_verified:'进程身份已核实（仅查看）',port_only:'仅端口观察',
 start:'启动',stop:'停止',restart:'重启'
};
const label=value=>labels[value]||'待核实';
const timestamp=value=>{
 const date=new Date(value);
 return value&&!Number.isNaN(date.getTime())?date.toLocaleString('zh-CN',{hour12:false}):'—';
};
const statusClass=value=>['running','listener_verified','owned_listener'].includes(value)?'runtime-ok':
 ['stopped','loaded','observed','reachable_unverified','unverified','port_only','unknown','not_configured'].includes(value)?'runtime-muted':'runtime-error';

function renderServices(){
 const container=$('#project-services-list');
 if(!container)return;
 if(!state.admin||!snapshot){container.textContent='';return;}
 const projects=Array.isArray(snapshot.projects)?snapshot.projects:[];
 const services=projects.flatMap(p=>p.services||[]);
 const running=services.filter(s=>s.status==='running').length;
 const verified=services.filter(s=>s.health==='listener_verified').length;
 $('#project-services-summary').innerHTML='<div class="runtime-stats">'+
  '<span><strong>'+projects.length+'</strong> 个项目</span><span><strong>'+services.length+'</strong> 个登记服务</span>'+
  '<span><strong>'+running+'</strong> 个运行中</span><span><strong>'+verified+'</strong> 个监听已核实</span></div>'+
  '<small>最后采样：'+escapeHTML(timestamp(snapshot.checked_at))+'</small>'+
  (snapshot.configured?'':'<p>尚未登记本机服务。项目列表保留；请在本机登记明确允许管理的服务。</p>');
 container.innerHTML=projects.map(p=>{
  const rows=(p.services||[]).map(s=>{
   const ports=Array.isArray(s.ports)?s.ports:[];
   const actions=Array.isArray(s.actions)?s.actions.filter(a=>['start','stop','restart'].includes(a)):[];
   const buttons=actions.map(action=>'<button type="button" class="'+(action==='stop'?'danger':'quiet')+'" data-runtime-action="'+action+'" data-runtime-project="'+escapeHTML(p.id)+'" data-runtime-service="'+escapeHTML(s.id)+'" '+(pending?'disabled':'')+'>'+label(action)+'</button>').join('');
   return '<div class="runtime-row">'+
    '<div class="runtime-service-name"><strong>'+escapeHTML(s.name)+'</strong><small>'+escapeHTML(s.label||'本机端口')+'</small></div>'+
    '<div class="runtime-cell"><small>状态</small><span class="runtime-status '+statusClass(s.status)+'">'+label(s.status)+'</span><small>'+(s.pid?'PID '+escapeHTML(s.pid):'PID —')+'</small></div>'+
    '<div class="runtime-cell"><small>端口</small>'+(ports.length?ports.map(port=>'<div class="runtime-port"><code>'+escapeHTML(port.port)+'</code><span class="'+statusClass(port.status)+'">'+label(port.status)+'</span>'+(Array.isArray(port.addresses)&&port.addresses.length?'<small>'+escapeHTML(port.addresses.join(' · '))+(port.listener_pid&&port.listener_pid!==s.pid?' · PID '+escapeHTML(port.listener_pid):'')+'</small>':'')+'</div>').join(''):'<span>—</span>')+'</div>'+
    '<div class="runtime-cell"><small>健康 / 身份</small><span class="'+statusClass(s.health)+'">'+label(s.health)+'</span><small>'+label(s.identity)+'</small></div>'+
    '<div class="runtime-actions">'+(buttons||'<span class="meta">仅查看</span>')+'</div>'+
    (s.message?'<p class="runtime-message meta">'+escapeHTML(s.message)+'</p>':'')+'</div>';
  }).join('');
  return '<article class="panel-card runtime-project"><div class="runtime-project-title"><div><h3>'+escapeHTML(p.name)+'</h3><small>'+escapeHTML(p.id)+'</small></div><span class="badge">'+(p.services||[]).length+' 个服务</span></div>'+
   (rows||'<p class="runtime-empty meta">无登记服务 · 不代表该项目没有运行进程</p>')+'</article>';
 }).join('');
}

async function loadServices({manual=false}={}){
 if(!state.admin||state.view!=='project-services'||refreshing||pending)return;
 refreshing=true;
 const button=$('#project-services-refresh');
 button.disabled=true;
 try{
  const next=await api('/api/project-services',{timeoutMs:12000});
  if(state.admin&&state.view==='project-services'){
   snapshot=next;
   renderServices();
  }
 }catch(error){
  if(state.admin&&state.view==='project-services'){
   // Stale results cannot retain clickable controls after a failed refresh.
   snapshot=null;
   renderServices();
   $('#project-services-summary').textContent='本次采样失败：'+error.message;
   if(manual)notice(error.message,'error');
  }
 }finally{
  refreshing=false;
  button.disabled=pending;
 }
}

async function controlService(button){
 if(pending||refreshing||!needAdmin())return;
 const project=snapshot?.projects?.find(p=>p.id===button.dataset.runtimeProject);
 const service=project?.services?.find(s=>s.id===button.dataset.runtimeService);
 const action=button.dataset.runtimeAction;
 if(!service?.actions?.includes(action))return;
 const revision=service.revision;
 pending=true;
 renderServices();
 const refresh=$('#project-services-refresh');
 refresh.disabled=true;
 try{
  const confirmed=await confirmAction({
   title:'确认'+label(action)+'服务',
   message:label(action)+' '+project.name+' / '+service.name+'？',
   detail:'仅操作此登记的本机 LaunchAgent。'+(action==='start'?'启动前将重新校验身份和端口。':'正在使用的连接可能短暂中断，请确认当前工作已保存。'),
   confirmLabel:label(action)
  });
  if(!confirmed||!state.admin||state.view!=='project-services')return;
  const result=await api('/api/projects/'+encodeURIComponent(project.id)+'/services/'+encodeURIComponent(service.id)+'/control',{
   method:'POST',headers:{'Content-Type':'application/json'},
   body:JSON.stringify({action,expected_revision:revision}),timeoutMs:36000
  });
  notice(result.message||'操作结果等待核实',result.verified?'success':'warning',8000);
 }catch(error){
  notice(error.message,'error',8000);
 }finally{
  pending=false;
  refresh.disabled=false;
  snapshot=null;
  renderServices();
  // On any unknown receipt, only refresh; never automatically resend.
  await loadServices();
 }
}

export function initProjectServices(){
 if(!document.querySelector('link[data-ils-project-services-style]')){
  const link=document.createElement('link');link.rel='stylesheet';link.href='/project-services.css';
  link.dataset.ilsProjectServicesStyle='1';document.head.appendChild(link);
 }
 $('#project-services-refresh').onclick=()=>loadServices({manual:true});
 $('#project-services-list').addEventListener('click',event=>{
  const button=event.target.closest('[data-runtime-action]');
  if(button)void controlService(button);
 });
 window.addEventListener('view-changed',event=>{
  if(event.detail.view==='project-services')void loadServices();
 });
 window.addEventListener('admin-loaded',()=>{if(state.view==='project-services')void loadServices();});
 window.addEventListener('admin-cleared',()=>{
  snapshot=null;
  renderServices();
  $('#project-services-summary').textContent='需要管理员验证';
 });
 setInterval(()=>{
  if(!document.hidden&&state.admin&&state.view==='project-services')void loadServices();
 },15000);
 if(state.view==='project-services')void loadServices();
}
