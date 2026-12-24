const {chromium,devices}=require('playwright'), http=require('http'), fs=require('fs'), path=require('path'), assert=require('node:assert/strict');
const root=path.resolve(process.env.ILS_WEB_ROOT||path.join(__dirname,'../web'));
const server=http.createServer((req,res)=>{
 const u=new URL(req.url,'http://localhost');const f=path.join(root,u.pathname==='/'?'index.html':u.pathname.slice(1));
 if(!f.startsWith(root+path.sep)||!fs.existsSync(f)||!fs.statSync(f).isFile()){res.writeHead(404);return res.end()}
 const types={'.js':'text/javascript','.html':'text/html','.css':'text/css','.svg':'image/svg+xml'};
 res.writeHead(200,{'Content-Type':types[path.extname(f)]||'application/octet-stream'});fs.createReadStream(f).pipe(res);
});
(async()=>{
 await new Promise(r=>server.listen(0,'127.0.0.1',r));
 const origin='http://127.0.0.1:'+server.address().port;
 const b=await chromium.launch({headless:true,executablePath:process.env.ILS_CHROME_EXECUTABLE||undefined});
 try{
 const p=await b.newPage({...devices['iPhone 13']});
 let mode='fail', projects=[{id:'alpha',name:'Alpha'},{id:'beta',name:'Beta'}];
 const release={id:'123abc',project_id:'alpha',version:'1.0.0',build:123,platform:'ios',architecture:'arm64',channel:'dev',variant:'default',filename:'alpha.ipa',size:123,created_at:'2026-12-24T19:00:00Z',delivery:'artifact'};
 await p.route('**/api/**',async route=>{
  const u=new URL(route.request().url()), q=u.pathname;
  if(q==='/api/projects')return route.fulfill({json:projects});
  if(q.endsWith('/releases')||q.endsWith('/internal-test-records')){
   if(mode==='fail')return route.fulfill({status:503,json:{error:'fixture temporary outage'}});
   if(mode==='partial'&&q.endsWith('/releases'))return route.fulfill({status:503,json:{error:'fixture deferred'}});
   return route.fulfill({json:q.endsWith('/releases')&&q.includes('/alpha/')?[release]:[]});
  }
  if(q.endsWith('/icon'))return route.fulfill({status:404,body:''});
  return route.fulfill({json:{}});
 });
 await p.goto(origin);const overview=p.locator('#overview-latest');
 await overview.getByText('构建记录暂时无法完整读取').waitFor();
 assert.equal(await overview.getByText('暂无构建或发布').count(),0);
 assert.ok((await p.locator('#overview-stats').innerText()).includes('—'));
 mode='good';await overview.getByRole('button',{name:'重试'}).click();await overview.getByText('build 123',{exact:false}).waitFor();
 assert.equal(await overview.locator('.release-card').count(),1);
 mode='partial';await p.locator('[data-view=releases]').click();await p.locator('#refresh').click();await p.locator('#releases').getByText('构建记录暂时无法完整读取').waitFor();await p.locator('[data-view=overview]').click();await overview.getByText('构建记录暂时无法完整读取').waitFor();assert.equal(await overview.locator('.release-card').count(),1);
 mode='fail';await p.locator('[data-project=beta]').click();await overview.getByText('构建记录暂时无法完整读取').waitFor();assert.equal(await overview.locator('.release-card').count(),0);assert.equal(await overview.getByText('暂无构建或发布').count(),0);
 mode='good';await overview.getByRole('button',{name:'重试'}).click();await overview.getByText('暂无构建或发布').waitFor();
 assert.equal(await overview.locator('.release-card').count(),0);
 console.log('5 isolated guest mobile cases PASS: error not empty; retry; same project stale retained; no cross-project leak; confirmed actual empty');
 }finally{await b.close();server.closeAllConnections();server.close()}
})().catch(e=>{console.error(e);server.closeAllConnections();server.close();process.exitCode=1})
