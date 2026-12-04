import {$,state,api,escapeHTML} from './core.js';

const matchLabels={matched:'本机有效签名身份匹配',no_local_identity:'未找到本机签名身份',team_mismatch:'Team 不匹配',expired_or_not_yet_valid:'证书不在有效期',unknown:'未确认'};
const validityLabels={valid:'有效',expiring:'30 天内到期',expired:'已过期',unknown:'有效期未知'};
function assetRow(a,kind){
 const secondary=[a.identifier||a.bundle_id||a.bundle_resource_id,a.platform,a.type,a.state].filter(Boolean).join(' · ');
 const details=[a.expiration?('到期 '+a.expiration.slice(0,10)):'',validityLabels[a.validity],matchLabels[a.local_match]].filter(Boolean).join(' · ');
 return '<div class="release"><strong>'+escapeHTML(a.name||a.id)+'</strong><div class="meta">'+escapeHTML(secondary)+'</div>'+(details?'<div class="meta">'+escapeHTML(details)+'</div>':'')+'</div>';
}
function renderInventory(root,data,filter=''){
 const terms=filter.trim().toLowerCase();
 const sections=[['应用标识 / Identifiers',data.identifiers],['签名证书 / Certificates',data.certificates],['描述文件 / Profiles',data.profiles]];
 root.innerHTML='<p class="meta">Apple Team '+escapeHTML(data.team_id)+' · '+escapeHTML(data.key_type)+' · '+escapeHTML(data.checked_at)+'</p>'+
 (data.local_error?'<p class="form-error">'+escapeHTML(data.local_error)+'</p>':'')+
 sections.map(([label,section])=>{
  const rows=section.assets||[];
  const shown=rows.filter(a=>[a.name,a.identifier,a.bundle_id,a.type,a.platform,a.state].join(' ').toLowerCase().includes(terms));
  return '<details open><summary>'+escapeHTML(label)+' · '+rows.length+(section.complete?'':'（读取不完整）')+'</summary>'+
   (section.error?'<p class="form-error">'+escapeHTML(section.error)+'</p>':'')+
   (shown.length?shown.map(a=>assetRow(a,label)).join(''):'<p class="meta">'+(section.complete?'无匹配资产':'无法确认资产是否存在')+'</p>')+'</details>';
 }).join('');
}
export function mountSigningInventory(grid){
 if(!grid||$('#apple-signing-inventory'))return;
 const card=document.createElement('article');
 card.id='apple-signing-inventory';
 card.className='panel-card settings-card global-settings-card';
 card.innerHTML='<div class="section-heading"><h2>Apple 签名资产</h2><span class="meta">全局 · 只读检查</span></div><p>查询 Apple Identifiers、Certificates 与 Profiles，匹配本机有效代码签名身份。匹配不代表描述文件已经安装或签名权限齐全。</p><div class="download-row"><button type="button" data-signing-refresh>查询签名资产</button><input type="search" data-signing-filter placeholder="按名称、Bundle ID 或类型筛选" aria-label="筛选签名资产"></div><div data-signing-results aria-live="polite" class="meta">点击查询，检查当前 Team API Key 的 Provisioning 读取权限。</div>';
 grid.appendChild(card);
 const button=card.querySelector('[data-signing-refresh]');
 const root=card.querySelector('[data-signing-results]');
 const filter=card.querySelector('[data-signing-filter]');
 let data=null, generation=0;
 filter.addEventListener('input',()=>{if(data&&state.admin)renderInventory(root,data,filter.value);});
 button.addEventListener('click',async()=>{
  if(!state.admin||button.disabled)return;
  const current=++generation;
  button.disabled=true;data=null;root.textContent='正在查询 Apple 签名资产…';
  try{
   const result=await api('/api/apple-signing/inventory',{timeoutMs:95000});
   if(current!==generation||!state.admin)return;
   data=result;renderInventory(root,data,filter.value);
  }catch(error){
   if(current===generation&&state.admin)root.textContent=error.message;
  }finally{if(current===generation)button.disabled=false;}
 });
 window.addEventListener('admin-cleared',()=>{
  generation++;data=null;filter.value='';button.disabled=false;
  root.textContent='点击查询，检查当前 Team API Key 的 Provisioning 读取权限。';
 });
}
