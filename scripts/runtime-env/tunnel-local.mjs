// Canonical local UI login. No issued token is fabricated or installed by a test.
export async function enterLocalTunnelLogin(h,page,name){
 const origin=h.c.origins.control
 await page.setViewportSize({width:1440,height:1000})
 await page.evaluate(origin=>{if(location.origin===origin)localStorage.removeItem('token')},origin)
 await page.goto('about:blank')
 await page.goto(origin+'/#/login')
 await page.getByPlaceholder('请输入用户名',{exact:true}).fill(h.c.people[name].username)
 await page.getByPlaceholder('请输入密码',{exact:true}).fill(h.c.people[name].password)
 await page.getByRole('button',{name:/登\s*录/}).click()
 await page.getByRole('main').getByRole('heading',{name:'工作台',exact:true}).waitFor()
 if(!['nomember','unbound','operator'].includes(name))await page.getByRole('combobox',{name:'当前空间',exact:true}).selectOption('alpha')
}

// Only explicit same-origin Starter API requests use the UI's real local token.
// Gateway/upstream requests and their cookies remain untouched.
export async function humanRequest(page,path,method='GET',body){
 if(!path.startsWith('/api/starter/')||path.startsWith('//'))throw Error('same-origin Starter API path required')
 return page.evaluate(async({path,method,body})=>{
  const token=localStorage.getItem('token'),headers=token?{'x-token':token}:{}
  if(body!==undefined)headers['Content-Type']='application/json'
  const response=await fetch(path,{method,headers,...(body===undefined?{}:{body:JSON.stringify(body)})})
  const text=await response.text()
  let payload=null
  try{payload=text?JSON.parse(text):null}catch{payload={text}}
  return {status:response.status,body:payload}
 },{path,method,body})
}
