import {$,state,api,escapeHTML,notice} from './core.js';

let projects=[];
let pending=false;
const expanded=new Set();
const labels={ok:'可读取',detached:'Detached HEAD',not_configured:'未登记',not_git_or_unsafe:'非 Git 工作树或边界不符',invalid_path:'目录不在允许范围或不可读取',invalid_registration:'登记无效',unborn_or_unavailable:'无有效 HEAD',partial:'部分信息待核实',timeout:'检查超时 · 待核实',fresh:'远程已核实',stale:'远程信息已过期',error:'远程查询失败 · 待核实',not_checked:'未查询远程',unsupported_or_missing:'无受支持的 origin',origin_mismatch:'开发与构建 origin 不一致',same:'与基准一致',merged:'已包含于基准',fast_forward:'基准可快进至此',parallel:'与基准分叉',unknown:'待核实'};
const label=v=>labels[v]||'待核实';
const remoteError={query_failed:'远程查询未完成（网络、认证或主机核验）',timeout:'远程查询超时',invalid_listing_or_limit:'远程分支清单超限或格式未核实'};
const short=v=>v?escapeHTML(v.slice(0,12)):'—';
const count=v=>Number.isInteger(v)?escapeHTML(v):'—';
const time=v=>v&&!String(v).startsWith('0001-')?escapeHTML(new Date(v).toLocaleString('zh-CN',{hour12:false})):'—';
const e=escapeHTML;
const tone=v=>['ok','fresh','same','merged'].includes(v)?'git-ok':['error','origin_mismatch','invalid_registration','invalid_path','not_git_or_unsafe'].includes(v)?'git-error':'git-muted';
function checkout(v,remote){
 if(!v)return '<p class="meta git-absent">未单独登记开发源码。不要将构建工作树视为开发工作树。</p>';
 const title=v.role==='same_as_release'?'开发源码 · 与构建登记同一工作树':v.role==='development'?'开发源码工作树':v.role==='worktree'?'额外登记工作树':'发布构建工作树';
 const detached=v.status==='detached';
 const mismatch=v.expected_branch&&v.branch&&v.branch!==v.expected_branch;
 const statusLabel=detached&&v.role==='release'?'固定提交（Detached HEAD）':label(v.status);
 const dirty=v.tracked>0||v.untracked>0;
 const branches=(v.branches||[]).map(b=>'<tr><td data-label="分支"><strong>'+e(b.name)+'</strong>'+(b.name===v.branch?' <span class="badge">当前</span>':'')+'</td><td data-label="本地提交"><code title="'+e(b.local||'')+'">'+short(b.local)+'</code></td><td data-label="远程提交"><code title="'+e(b.remote||'')+'">'+short(b.remote)+'</code></td><td data-label="本地超前 / 落后">'+count(b.ahead)+' / '+count(b.behind)+'</td><td data-label="相对基准"><span class="'+tone(b.relation)+'">'+label(b.relation)+'</span><small>'+count(b.base_ahead)+' / '+count(b.base_behind)+'</small></td></tr>').join('');
 return '<section class="git-checkout"><div class="git-checkout-heading"><strong>'+title+'</strong><span class="'+tone(v.status)+'">'+statusLabel+'</span></div><div class="git-facts"><div><small>目录</small>'+e(v.directory||'—')+'</div><div><small>当前分支</small>'+e(v.branch||'—')+'</div><div><small>HEAD</small><code title="'+e(v.head||'')+'">'+short(v.head)+'</code></div><div><small>已跟踪变更 / 未跟踪</small><span class="'+(dirty?'git-error':'')+'">'+count(v.tracked)+' / '+count(v.untracked)+'</span></div></div><p class="meta">构建指定分支：'+e(v.expected_branch||'—')+(mismatch?' · <span class="git-error">与当前分支不同</span>':detached&&v.expected_branch?' · 固定提交与构建指定分支关系待远程核实':'')+'　·　来源：'+e(v.origin||'—')+(v.origin_transport?' ('+e(v.origin_transport.toUpperCase())+')':'')+'　·　采样：'+time(v.checked_at)+'</p><details class="git-branches"><summary>分支明细 · '+(v.branches||[]).length+' 条'+(v.truncated?'（显示上限）':'')+'</summary><p class="meta">'+(remote.status==='fresh'&&v.origin===remote.origin?'远程基准：'+e(remote.base||'待核实'):'未核实远程；仅显示本地记录')+'。基准关系统计优先使用远程分支头，缺少远程分支时使用本地头。仅为提交图关系，不代表审核通过或允许合并。</p><table><thead><tr><th>分支</th><th>本地提交</th><th>远程提交</th><th>本地超前 / 落后</th><th>相对基准（超前 / 落后）</th></tr></thead><tbody>'+branches+'</tbody></table></details></section>';
}
function render(){
 const list=$('#project-git-list');if(!state.admin){list.textContent='';return;}
 const open=[...list.querySelectorAll('article[data-git-id] details[open]')].map(d=>d.closest('article').dataset.gitId+':'+[...d.closest('article').querySelectorAll('details')].indexOf(d));
 expanded.clear();open.forEach(x=>expanded.add(x));
 list.innerHTML=projects.map(p=>{
  const r=p.remote||{};
  return '<article class="panel-card git-project" data-git-id="'+e(p.id)+'"><div class="git-project-heading"><div><h3>'+e(p.name)+'</h3><small>'+e(p.id)+' · '+(p.release_registered?'ILS 发布项目':'Git-only 项目')+' · '+e(r.origin||'origin 待核实')+'</small></div><div class="git-project-actions"><span class="'+tone(r.status)+'">'+label(r.status)+'</span><button type="button" data-git-refresh="'+e(p.id)+'" '+(pending?'disabled':'')+'>查询远程</button></div></div><p class="meta">最后成功：'+time(r.checked_at)+'　·　最后尝试：'+time(r.attempted_at)+(r.status==='fresh'?'　·　远程 '+count(r.branch_count)+' 个分支'+(r.transport?' · '+e(r.transport.toUpperCase())+' 同身份只读':''):r.error_code?'　·　'+e(remoteError[r.error_code]||'远程状态待核实'):'')+'</p>'+checkout(p.development,r)+(p.release_registered?(p.development?.role==='same_as_release'?'':checkout(p.release_checkout,r)):'<p class="meta git-absent">仅 Git 登记 · 无 ILS 构建关联</p>')+(p.worktrees||[]).map(v=>checkout(v,r)).join('')+'</article>';
 }).join('');
 list.querySelectorAll('article[data-git-id]').forEach(a=>[...a.querySelectorAll('details')].forEach((d,i)=>{d.open=expanded.has(a.dataset.gitId+':'+i);}));
 $('#project-git-summary').textContent=projects.length+' 个登记项目 · '+projects.filter(p=>p.release_registered).length+' 个 ILS 发布 · '+projects.filter(p=>p.remote?.status==='fresh').length+' 个远程已核实 · 本机 15 秒短缓存；需要时逐项目查询远程。';
}
async function load(target){
 if(pending||!state.admin||state.view!=='project-git')return;
 pending=true;$('#project-git-refresh').disabled=true;
 document.querySelectorAll('[data-git-refresh]').forEach(b=>b.disabled=true);
 $('#project-git-summary').textContent=target?'正在查询所选项目远程分支…':'正在读取本机 Git 工作树…';
 try{
  const data=await api(target?'/api/projects/'+encodeURIComponent(target)+'/git/refresh':'/api/project-git',{method:target?'POST':'GET',timeoutMs:23000});
  if(!state.admin||state.view!=='project-git')return;
  if(target){const p=data.projects?.[0];if(p){projects=projects.map(old=>old.id===target?p:old);notice(p.remote?.status==='fresh'?'远程分支查询完成':'远程未核实，请查看状态',p.remote?.status==='fresh'?'success':'warning');}}
  else projects=Array.isArray(data.projects)?data.projects:[];
  render();
 }catch(error){if(state.admin&&state.view==='project-git'){
  // Keep no stale claims after a failed request. No retry / remote auto polling.
  projects=[];render();$('#project-git-summary').textContent='本次检查失败：'+error.message+'。请刷新本机列表后再查询。';
 }}finally{pending=false;$('#project-git-refresh').disabled=false;document.querySelectorAll('[data-git-refresh]').forEach(b=>b.disabled=false);}
}
export function initProjectGit(){
 const link=document.createElement('link');link.rel='stylesheet';link.href='/project-git.css';document.head.appendChild(link);
 $('#project-git-refresh').onclick=()=>load();
 $('#project-git-list').addEventListener('click',event=>{const b=event.target.closest('[data-git-refresh]');if(b)void load(b.dataset.gitRefresh);});
 window.addEventListener('view-changed',event=>{if(event.detail.view==='project-git')void load();});
 window.addEventListener('admin-loaded',()=>{if(state.view==='project-git')void load();});
 window.addEventListener('admin-cleared',()=>{projects=[];expanded.clear();render();$('#project-git-summary').textContent='需要管理员验证';});
 // A visible page must not continue claiming a five-minute-old remote query
 // is fresh. Expiry is presentation-only; never start a network request here.
 setInterval(()=>{if(!state.admin||state.view!=='project-git'||pending)return;let changed=false;for(const p of projects){if(p.remote?.status==='fresh'&&Date.now()-Date.parse(p.remote.checked_at)>300000){changed=true;p.remote.status='stale';p.remote.base='';p.remote.branch_count=0;for(const v of [p.development,p.release_checkout,...(p.worktrees||[])]){if(v)v.branches=(v.branches||[]).filter(b=>b.local).map(b=>({name:b.name,local:b.local,relation:'unknown'}));}}}if(changed)render();},15000);
 if(state.view==='project-git')void load();
}
