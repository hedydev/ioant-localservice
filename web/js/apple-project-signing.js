import {$,state,api,escapeHTML} from './core.js';

export function mountProjectSigningCheck(grid){
 if(!grid||$('#project-signing-check'))return;
 const card=document.createElement('article');card.id='project-signing-check';card.className='panel-card settings-card global-settings-card';
 card.innerHTML='<div class="section-heading"><h2>项目签名权限检查</h2><span class="meta">只读 · 声明式</span></div><p>读取项目 .ils/project.json 的 signing_requirements，检查声明的 Target、Apple Capabilities、Profile Entitlements 与本地安装状态。不代表最终归档签名或云服务验证。</p><label>项目<select data-project></select></label><button type="button" data-load>读取签名需求</button><label>发布通道<select data-profile disabled></select></label><button type="button" data-check disabled>检查权限与 Profile</button><button type="button" data-plan disabled>生成缺失 Profile 准备计划</button><div data-report aria-live="polite"></div>';
 grid.appendChild(card);
 const project=card.querySelector('[data-project]'),profile=card.querySelector('[data-profile]'),load=card.querySelector('[data-load]'),check=card.querySelector('[data-check]'),out=card.querySelector('[data-report]');
 const planButton=card.querySelector("[data-plan]");
 let epoch=0,requirements=[],busy=false;
 function planControls(){planButton.disabled=busy||!profile.value;}
 const reset=()=>{epoch++;requirements=[];busy=false;profile.innerHTML='';profile.disabled=true;check.disabled=true;load.disabled=false;out.textContent='';planControls();};
 function projects(){if(busy)return;const prev=project.value;project.innerHTML='<option value="">选择项目</option>'+state.projects.map(p=>'<option value="'+escapeHTML(p.id)+'">'+escapeHTML(p.name||p.id)+'</option>').join('');if([...project.options].some(o=>o.value===prev))project.value=prev;else reset();}
 function describe(){const req=requirements.find(r=>r.profile_id===profile.value);check.disabled=busy||!req;planControls();out.innerHTML=req?'<p class="meta">'+escapeHTML(req.profile_type)+' · '+req.targets.length+' 个声明 Target</p>'+req.targets.map(t=>'<div class="release"><strong>'+escapeHTML(t.target)+'</strong><div class="meta">'+escapeHTML(t.bundle_id)+'</div><div class="meta">'+escapeHTML(t.capabilities.join(' · ')||'未声明额外 Capability')+'</div></div>').join(''):'';}
 project.addEventListener('change',reset);
 profile.addEventListener('change',()=>{epoch++;describe();});
 load.addEventListener('click',async()=>{
  if(!state.admin||!project.value||busy)return;
  reset();const current=++epoch;busy=true;load.disabled=true;project.disabled=true;out.textContent='读取项目签名需求…';
  try{const data=await api('/api/projects/'+encodeURIComponent(project.value)+'/signing-requirements',{timeoutMs:10000});if(current!==epoch||!state.admin)return;
   requirements=data.requirements||[];profile.innerHTML=requirements.map(r=>'<option value="'+escapeHTML(r.profile_id)+'">'+escapeHTML(r.profile_id)+'</option>').join('');
   profile.disabled=!requirements.length;
   if(!requirements.length)out.textContent='项目尚未声明 signing_requirements；不能自动推断 Target 或签名就绪。';else describe();
  }catch(e){if(current===epoch&&state.admin)out.textContent=e.message;}
  finally{if(current===epoch){busy=false;load.disabled=false;project.disabled=false;check.disabled=!profile.value;planControls();}}
 });
 check.addEventListener('click',async()=>{
  if(!state.admin||busy||!profile.value)return;
  const current=++epoch;busy=true;planControls();check.disabled=true;load.disabled=true;project.disabled=true;profile.disabled=true;out.textContent='正在核验 Apple Capabilities、Profile 权限与本地安装状态…';
  try{const data=await api('/api/projects/'+encodeURIComponent(project.value)+'/signing-preflight/'+encodeURIComponent(profile.value),{timeoutMs:110000});if(current!==epoch||!state.admin)return;
   out.innerHTML='<p class="meta">仅核验项目声明的权限，不等同于正式构建通过。</p>'+data.targets.map(t=>'<div class="release"><strong>'+escapeHTML(t.target)+'</strong><div class="meta">'+escapeHTML(t.bundle_id)+' · '+escapeHTML(({declared_checks_passed:'声明检查通过',needs_attention:'需要处理',unverified:'未确认'})[t.status]||t.status)+'</div><p>'+escapeHTML(t.message||'')+'</p>'+(t.missing_capabilities.length?'<div class="meta">缺少 Capability：'+escapeHTML(t.missing_capabilities.join(', '))+'</div>':'')+(t.missing_entitlements.length?'<div class="meta">未覆盖 Entitlement：'+escapeHTML(t.missing_entitlements.join(', '))+'</div>':'')+'</div>').join('');
  }catch(e){if(current===epoch&&state.admin)out.textContent=e.message;}
  finally{if(current===epoch){busy=false;check.disabled=false;load.disabled=false;project.disabled=false;profile.disabled=false;planControls();}}
 });
 planButton.addEventListener('click',async()=>{
  if(!state.admin||busy||!profile.value)return;
  const current=++epoch;busy=true;planControls();check.disabled=true;load.disabled=true;project.disabled=true;profile.disabled=true;
  out.textContent='正在生成只读准备计划…';
  try{
   const data=await api('/api/projects/'+encodeURIComponent(project.value)+'/signing-preparation/'+encodeURIComponent(profile.value),{timeoutMs:110000});
   if(current!==epoch||!state.admin)return;
   const labels={ready:'已就绪',install:'下载安装',create:'建议创建',blocked:'需要处理'};
   out.innerHTML='<p>已就绪 '+data.ready_count+' · 安装 '+data.install_count+' · 创建 '+data.create_count+' · 阻塞 '+data.blocked_count+'</p><p class="meta">发行证书：'+escapeHTML(data.certificate_name)+'。计划仅供核验，不执行写入；创建后仍需验证 Entitlements。</p>'+data.rows.map(r=>'<div class="release"><strong>'+escapeHTML(r.target)+'</strong><div class="meta">'+escapeHTML(r.bundle_id)+' · '+escapeHTML(labels[r.action]||r.action)+'</div><p>'+escapeHTML(r.message||'')+'</p>'+(r.profile_id?'<div class="meta">Profile '+escapeHTML(r.profile_id)+'</div>':'')+(r.certificate_id?'<div class="meta">Certificate '+escapeHTML(r.certificate_id)+'</div>':'')+'</div>').join('');
  }catch(e){if(current===epoch&&state.admin)out.textContent=e.message;}
  finally{if(current===epoch){busy=false;check.disabled=false;load.disabled=false;project.disabled=false;profile.disabled=false;planControls();}}
 });
 window.addEventListener('admin-cleared',()=>{reset();project.disabled=false;project.value='';});
 window.addEventListener('data-refreshed',projects);window.addEventListener('admin-loaded',projects);window.addEventListener('view-changed',()=>{if(state.view==='apple')projects();});projects();
}
