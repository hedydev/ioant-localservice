import {state,api,escapeHTML,confirmAction,notice} from './core.js';

const types=[['IOS_APP_STORE','iOS App Store'],['MAC_APP_STORE','macOS App Store']];
const labels={create:'创建',reuse:'复用',completed:'已安装',install_failed:'安装失败',create_unconfirmed:'创建未确认',blocked:'已阻止',not_run:'未执行'};
function compatible(t,c){return c.local_match==='matched'&&['valid','expiring'].includes(c.validity)&&(t==='IOS_APP_STORE'?['DISTRIBUTION','IOS_DISTRIBUTION']:['DISTRIBUTION','MAC_APP_DISTRIBUTION']).includes(c.type);}
function bundleCompatible(t,b){return !b.identifier?.includes('*')&&(t==='IOS_APP_STORE'?['IOS','UNIVERSAL']:['MAC_OS','UNIVERSAL']).includes(b.platform);}
function options(rows,label){return '<option value="">请选择</option>'+rows.map(a=>'<option value="'+escapeHTML(a.id)+'">'+escapeHTML(label(a))+'</option>').join('');}
export function mountProfileBatch(card){
 const section=document.createElement('section');
 section.hidden=true;
 section.innerHTML='<h3>批量准备 App Store Profile</h3><p class="meta">一次预览最多 10 个 Target，可混合 iOS 和 macOS。先预览，再确认执行；失败时停止剩余操作。</p><div data-batch-rows></div><div class="download-row"><button type="button" data-batch-add>添加 Target</button><button type="button" data-batch-plan>预览计划</button><button type="button" data-batch-apply disabled>确认执行</button></div><div data-batch-output aria-live="polite"></div>';
 card.appendChild(section);
 const rows=section.querySelector('[data-batch-rows]'),output=section.querySelector('[data-batch-output]'),add=section.querySelector('[data-batch-add]'),preview=section.querySelector('[data-batch-plan]'),apply=section.querySelector('[data-batch-apply]');
 let inventory=null,plan=null,payload=null,busy=false,epoch=0,outerBusy=false;
 function controls(){section.querySelectorAll('select,button').forEach(e=>e.disabled=busy||outerBusy);add.disabled=busy||outerBusy||rows.children.length>=10;apply.disabled=busy||outerBusy||!plan;}
 function invalidate(){plan=null;payload=null;output.textContent='';controls();}
 function fill(row){
  const t=row.querySelector('[data-type]').value,b=row.querySelector('[data-bundle]'),c=row.querySelector('[data-cert]');
  const oldB=b.value,oldC=c.value;
  b.innerHTML=options(inventory.identifiers.assets.filter(x=>bundleCompatible(t,x)),x=>x.identifier);
  c.innerHTML=options(inventory.certificates.assets.filter(x=>compatible(t,x)),x=>x.name+' · '+x.type+' · '+x.id);
  if([...b.options].some(o=>o.value===oldB))b.value=oldB;
  if([...c.options].some(o=>o.value===oldC))c.value=oldC;
 }
 function addRow(){
  if(!inventory||rows.children.length>=10)return;
  const row=document.createElement('div');row.className='release';
  row.innerHTML='<label>类型<select data-type>'+types.map(([v,l])=>'<option value="'+v+'">'+l+'</option>').join('')+'</select></label><label>Bundle ID<select data-bundle></select></label><label>发行证书<select data-cert></select></label><button type="button" class="quiet" data-remove>移除</button>';
  rows.appendChild(row);fill(row);invalidate();
 }
 function render(result,isPlan){
  output.innerHTML=(isPlan?'<p>计划：创建 '+result.create_count+' · 复用 '+result.reuse_count+'</p>':'<p>已完成 '+result.completed+' / '+result.rows.length+(result.stopped?' · 剩余操作已停止':'')+'</p>')+result.rows.map(r=>'<div class="release"><strong>'+escapeHTML(r.bundle_id)+'</strong><div class="meta">'+escapeHTML(r.profile_type)+' · '+escapeHTML(r.certificate_name||r.certificate_id)+' · '+escapeHTML(labels[r.action]||r.action)+(r.status?' · '+escapeHTML(labels[r.status]||r.status):'')+'</div>'+(r.result?.profile_id?'<div class="meta">Profile '+escapeHTML(r.result.profile_id)+' · '+escapeHTML(r.result.profile_action)+'</div>':'')+(r.error?'<p class="form-error">'+escapeHTML(r.error)+'</p>':'')+'</div>').join('');
 }
 add.addEventListener('click',addRow);
 rows.addEventListener('change',event=>{if(event.target.matches('[data-type]'))fill(event.target.closest('.release'));invalidate();});
 rows.addEventListener('click',event=>{if(event.target.closest('[data-remove]')){event.target.closest('.release').remove();invalidate();}});
 preview.addEventListener('click',async()=>{
  if(!inventory||busy||outerBusy||!state.admin)return;
  const items=[...rows.children].map(row=>({profile_type:row.querySelector('[data-type]').value,bundle_resource_id:row.querySelector('[data-bundle]').value,certificate_id:row.querySelector('[data-cert]').value}));
  if(!items.length||items.some(x=>!x.bundle_resource_id||!x.certificate_id)){notice('请为每个 Target 选择 Bundle ID 和证书','error');return;}
  invalidate();const current=++epoch;
  const request={team_id:inventory.team_id,items};busy=true;controls();output.textContent='正在检查 Apple 资产…';
  try{const data=await api('/api/apple-signing/profile-batch/plan',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(request),timeoutMs:250000});
   if(current!==epoch||!state.admin)return;
   payload=request;plan=data;render(data,true);
  }catch(e){if(current===epoch&&state.admin)output.textContent=e.message;}
  finally{if(current===epoch){busy=false;controls();}}
 });
 apply.addEventListener('click',async()=>{
  if(!plan||!payload||busy||outerBusy||!state.admin)return;
  const current=epoch,confirmedPlan=plan,confirmedPayload=payload;
  if(!await confirmAction({title:'执行批量签名准备',message:'创建 '+plan.create_count+' 个、复用 '+plan.reuse_count+' 个 Profile',detail:'仅处理已预览的 Target。不会撤销证书或删除 Profile，失败后停止。',confirmLabel:'确认执行'}))return;
  if(current!==epoch||plan!==confirmedPlan||busy||outerBusy||!state.admin)return;
  busy=true;plan=null;payload=null;controls();output.textContent='正在逐项准备 Profile，请勿重复提交…';
  try{const data=await api('/api/apple-signing/profile-batch/apply',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...confirmedPayload,plan_digest:confirmedPlan.digest,confirm:true}),timeoutMs:250000});
   if(current!==epoch||!state.admin)return;
   render(data,false);notice(data.stopped?'批量准备已停止，请核对逐项结果':'批量准备完成',data.stopped?'error':'success',10000);
  }catch(e){if(current===epoch&&state.admin)output.textContent=e.message+'；请重新查询 Apple 资产，不要盲目重试。';}
  finally{if(current===epoch){busy=false;controls();}}
 });
 return {
  load(data){inventory=data;epoch++;busy=false;rows.textContent='';invalidate();section.hidden=!(data.identifiers.complete&&data.certificates.complete&&data.profiles.complete&&!data.local_error);if(!section.hidden)addRow();},
  clear(){epoch++;inventory=null;plan=null;payload=null;busy=false;section.hidden=true;rows.textContent='';output.textContent='';controls();},
  setOuterBusy(value){outerBusy=value;controls();},
  isBusy(){return busy;}
 };
}
