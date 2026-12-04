import {$,state,api,escapeHTML,confirmAction,notice} from './core.js';
import {mountProfileBatch} from './apple-profile-batch.js';

const matchLabels={matched:'本机有效签名身份匹配',no_local_identity:'未找到本机签名身份',team_mismatch:'Team 不匹配',expired_or_not_yet_valid:'证书不在有效期',unknown:'未确认'};
const validityLabels={valid:'有效',expiring:'30 天内到期',expired:'已过期',unknown:'有效期未知'};
const installLabels={installed:'本机已发现有效 Profile',not_installed:'本机未安装',unknown:'本机状态未确认'};
const compatible=(type,cert)=>cert.local_match==='matched'&&['valid','expiring'].includes(cert.validity)&&(type==='IOS_APP_STORE'?['DISTRIBUTION','IOS_DISTRIBUTION']:['DISTRIBUTION','MAC_APP_DISTRIBUTION']).includes(cert.type);
const bundleCompatible=(type,bundle)=>!bundle.identifier?.includes('*')&&(type==='IOS_APP_STORE'?['IOS','UNIVERSAL']:['MAC_OS','UNIVERSAL']).includes(bundle.platform);
function assetRow(a,kind){
 const secondary=[a.identifier||a.bundle_id||a.bundle_resource_id,a.platform,a.type,a.state].filter(Boolean).join(' · ');
 const details=[a.expiration?('到期 '+a.expiration.slice(0,10)):'',validityLabels[a.validity],matchLabels[a.local_match],installLabels[a.local_install]].filter(Boolean).join(' · ');
 const capability=kind==='identifiers'?'<button type="button" class="quiet" data-capability-id="'+escapeHTML(a.id)+'">查看 Capabilities</button><div data-capability-result class="meta"></div>':'';
 const install=kind==='profiles'&&a.state==='ACTIVE'&&['valid','expiring'].includes(a.validity)&&/^(IOS_APP_|MAC_APP_|MAC_CATALYST_APP_)/.test(a.type||'')?'<button type="button" class="quiet" data-profile-install="'+escapeHTML(a.id)+'">'+(a.local_install==='installed'?'验证并安装':'下载并安装')+'</button>':'';
 return '<div class="release"><strong>'+escapeHTML(a.name||a.id)+'</strong><div class="meta">'+escapeHTML(secondary)+'</div>'+(details?'<div class="meta">'+escapeHTML(details)+'</div>':'')+install+capability+'</div>';
}
function renderInventory(root,data,filter=''){
 const terms=filter.trim().toLowerCase();
 const sections=[['应用标识 / Identifiers','identifiers'],['签名证书 / Certificates','certificates'],['描述文件 / Profiles','profiles']];
 root.innerHTML='<p class="meta">Apple Team '+escapeHTML(data.team_id)+' · '+escapeHTML(data.key_type)+' · '+escapeHTML(data.checked_at)+'</p>'+
 (data.local_error?'<p class="form-error">'+escapeHTML(data.local_error)+'</p>':'')+
 '<p class="meta">本机有效 Profile：'+escapeHTML(data.local_profiles?.count??'未知')+(data.local_profiles?.complete?'':' · 扫描不完整')+'</p>'+
 (data.local_profiles?.error?'<p class="form-error">'+escapeHTML(data.local_profiles.error)+'</p>':'')+
 sections.map(([label,key])=>{
  const section=data[key],rows=section.assets||[];
  const shown=rows.filter(a=>[a.name,a.identifier,a.bundle_id,a.type,a.platform,a.state].join(' ').toLowerCase().includes(terms));
  return '<details open><summary>'+escapeHTML(label)+' · '+rows.length+(section.complete?'':'（读取不完整）')+'</summary>'+
   (section.error?'<p class="form-error">'+escapeHTML(section.error)+'</p>':'')+
   (shown.length?shown.map(a=>assetRow(a,key)).join(''):'<p class="meta">'+(section.complete?'无匹配资产':'无法确认资产是否存在')+'</p>')+'</details>';
 }).join('');
}
function fillPrepare(card,data){
 const form=card.querySelector('[data-profile-prepare]');
 const type=form.elements.profile_type.value;
 const bundles=form.elements.bundle_resource_id,certs=form.elements.certificate_id;
 const oldBundle=bundles.value,oldCert=certs.value;
 const options=(items,label)=>'<option value="">请选择</option>'+items.map(a=>'<option value="'+escapeHTML(a.id)+'">'+escapeHTML(label(a))+'</option>').join('');
 bundles.innerHTML=options(data.identifiers.assets.filter(b=>bundleCompatible(type,b)),a=>a.identifier);
 certs.innerHTML=options(data.certificates.assets.filter(c=>compatible(type,c)),a=>a.name+' · '+a.type+' · '+a.id);
 if([...bundles.options].some(o=>o.value===oldBundle))bundles.value=oldBundle;
 if([...certs.options].some(o=>o.value===oldCert))certs.value=oldCert;
 form.hidden=!(data.identifiers.complete&&data.certificates.complete&&data.profiles.complete&&!data.local_error);
}
export function mountSigningInventory(grid){
 if(!grid||$('#apple-signing-inventory'))return;
 const card=document.createElement('article');
 card.id='apple-signing-inventory';
 card.className='panel-card settings-card global-settings-card';
 card.innerHTML='<div class="section-heading"><h2>Apple 签名资产</h2><span class="meta">全局 · Profile 管理</span></div><p>查询 Apple 签名资产，匹配本机签名身份与 Profile。App Store Profile 优先复用，缺失时经确认创建并安装。安装状态不代表完整权限及构建验证。</p><div class="download-row"><button type="button" data-signing-refresh>查询签名资产</button><input type="search" data-signing-filter placeholder="按名称、Bundle ID 或类型筛选" aria-label="筛选签名资产"></div><form data-profile-prepare hidden><h3>准备 App Store Profile</h3><label>类型<select name="profile_type"><option value="IOS_APP_STORE">iOS App Store</option><option value="MAC_APP_STORE">macOS App Store</option></select></label><label>Bundle ID<select name="bundle_resource_id" required></select></label><label>发行证书<select name="certificate_id" required></select></label><button type="submit">复用或创建并安装</button><p class="meta">不修改 Identifiers、Capabilities、证书及其他 Profile。</p></form><div data-signing-results aria-live="polite" class="meta">点击查询，检查当前 Team API Key 的 Provisioning 读取权限。</div>';
 grid.appendChild(card);
 const button=card.querySelector('[data-signing-refresh]');
 const root=card.querySelector('[data-signing-results]');
 const filter=card.querySelector('[data-signing-filter]');
 const form=card.querySelector('[data-profile-prepare]');
 const batch=mountProfileBatch(card);
 let data=null,generation=0,busy=false;
 function setBusy(value){busy=value;batch.setOuterBusy(value);button.disabled=value;filter.disabled=value;form.querySelectorAll('select,button').forEach(e=>e.disabled=value);root.querySelectorAll('button').forEach(e=>e.disabled=value);}
 async function refresh(){
  if(!state.admin||busy||batch.isBusy())return;
  const current=++generation;
  setBusy(true);batch.clear();data=null;form.hidden=true;root.textContent='正在查询 Apple 签名资产及本机 Profile…';
  try{
   const result=await api('/api/apple-signing/inventory',{timeoutMs:95000});
   if(current!==generation||!state.admin)return;
   data=result;renderInventory(root,data,filter.value);fillPrepare(card,data);batch.load(data);
  }catch(error){if(current===generation&&state.admin)root.textContent=error.message;}
  finally{if(current===generation)setBusy(false);}
 }
 async function mutate(path,payload){
  if(!state.admin||busy||batch.isBusy())return;
  const current=++generation;
  setBusy(true);
  try{
   const result=await api(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload),timeoutMs:125000});
   if(current!==generation||!state.admin)return;
   const action=result.profile_action==='created'?'Apple 已创建 Profile':'已复用 Profile';
   if(result.install_status==='failed')notice(action+'，本机安装失败：'+result.install_error,'error',10000);
   else notice(action+' · '+(result.install_status==='already_installed'?'本机已有相同文件':'已安装到 Xcode'),'success');
  }catch(error){if(current===generation&&state.admin)notice(error.message+'；请先重新查询状态。','error',10000);}
  finally{if(current===generation){setBusy(false);await refresh();}}
 }
 filter.addEventListener('input',()=>{if(data&&state.admin&&!busy)renderInventory(root,data,filter.value);});
 button.addEventListener('click',refresh);
 form.elements.profile_type.addEventListener('change',()=>{if(data&&!busy)fillPrepare(card,data);});
 form.addEventListener('submit',async event=>{
  event.preventDefault();if(!data||busy||batch.isBusy()||!state.admin)return;
  const payload={team_id:data.team_id,profile_type:form.elements.profile_type.value,bundle_resource_id:form.elements.bundle_resource_id.value,certificate_id:form.elements.certificate_id.value,confirm_create:true};
  const bundle=data.identifiers.assets.find(a=>a.id===payload.bundle_resource_id),cert=data.certificates.assets.find(a=>a.id===payload.certificate_id);
  if(!bundle||!cert)return;
  const current=generation;
  if(await confirmAction({title:'准备 App Store Profile',message:bundle.identifier+' · '+payload.profile_type,detail:'证书：'+cert.name+'（'+cert.id+'）。优先复用有效 Profile，仅缺失时创建；不会删除现有资产。',confirmLabel:'确认准备'})&&current===generation)await mutate('/api/apple-signing/profiles/prepare',payload);
 });
 root.addEventListener('click',async event=>{
  const capability=event.target.closest('[data-capability-id]');
  if(capability&&state.admin&&!busy&&!batch.isBusy()){
   const epoch=generation,output=capability.parentElement.querySelector('[data-capability-result]');
   capability.disabled=true;output.textContent='查询中…';
   try{const result=await api('/api/apple-signing/bundles/'+encodeURIComponent(capability.dataset.capabilityId)+'/capabilities',{timeoutMs:35000});if(epoch===generation&&state.admin)output.textContent=result.capabilities.join(' · ')||'未返回已启用 Capability';}
   catch(e){if(epoch===generation&&state.admin)output.textContent=e.message;}
   finally{if(epoch===generation)capability.disabled=false;}
   return;
  }
  const target=event.target.closest('[data-profile-install]');
  if(!target||!data||busy||batch.isBusy()||!state.admin)return;
  const profile=data.profiles.assets.find(a=>a.id===target.dataset.profileInstall);
  if(!profile)return;
  const current=generation,team=data.team_id;
  if(await confirmAction({title:'安装描述文件',message:profile.name,detail:'下载到本机 Xcode Profile 目录，不覆盖不同内容或修改 Apple 后台。',confirmLabel:'安装'})&&current===generation)await mutate('/api/apple-signing/profiles/'+encodeURIComponent(profile.id)+'/install',{team_id:team});
 });
 window.addEventListener('admin-cleared',()=>{generation++;batch.clear();data=null;filter.value='';form.hidden=true;setBusy(false);root.textContent='点击查询，检查当前 Team API Key 的 Provisioning 读取权限。';});
}
