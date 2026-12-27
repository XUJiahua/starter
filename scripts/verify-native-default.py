import json, subprocess, os, time, urllib.request, urllib.error, argparse, base64, tempfile, shutil, ctypes
from pathlib import Path
parser=argparse.ArgumentParser();parser.add_argument('--target',required=True);parser.add_argument('--personas',required=True);parser.add_argument('--out',required=True);args=parser.parse_args()
root=Path(args.out);root.mkdir(mode=0o700)
target=json.loads(Path(args.target).read_text());personas=json.loads(Path(args.personas).read_text())
assert target['mode']=='test' and target['state']=='ready' and target['targetKind']=='artifact'
assert target['origins']['local'].startswith('http://127.0.0.1:')

application=json.loads((Path(target['worktree'])/'web/application.json').read_text())
port=int(os.environ.get('STARTER_NATIVE_PORT','31970')); display_number=int(os.environ.get('STARTER_NATIVE_DISPLAY','191'))
assert 1024<=port<=65535 and 1<=display_number<=65535, 'invalid owned native resource numbers'
os.umask(0o077)
logs=[];processes=[];actions=[]
def launch(args,env):
 f=(root/(str(len(logs))+'.log')).open('wb');logs.append(f)
 p=subprocess.Popen(args,env=env,stdout=f,stderr=subprocess.STDOUT);processes.append(p);return p
def call(method,path,value=None):
 data=None if value is None else json.dumps(value).encode()
 try:
  with urllib.request.urlopen(urllib.request.Request('http://127.0.0.1:'+str(port)+path,data=data,method=method,headers={'Content-Type':'application/json'}),timeout=30) as r:return json.load(r)['value']
 except urllib.error.HTTPError as e:raise RuntimeError(e.read().decode())
try:
 assert not Path('/tmp/.X11-unix/X'+str(display_number)).exists(), 'display already occupied'
 import socket
 with socket.socket() as free:
  free.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
  free.bind(('127.0.0.1',port))
 runtime=Path(os.environ['STARTER_NATIVE_RUNTIME']) if os.environ.get('STARTER_NATIVE_RUNTIME') else Path(tempfile.mkdtemp(prefix='starter-008-native-'))
 env=os.environ.copy();env.pop('WAYLAND_DISPLAY',None);env.pop('GTK_MODULES',None);env.pop('NO_AT_BRIDGE',None);env.pop('AT_SPI_BUS_ADDRESS',None);env.pop('DBUS_STARTER_ADDRESS',None);env.pop('DBUS_STARTER_BUS_TYPE',None);env.update(DISPLAY=':'+str(display_number),GDK_BACKEND='x11',XDG_SESSION_TYPE='x11',MOZ_ENABLE_WAYLAND='0',XDG_RUNTIME_DIR=str(runtime),GTK_USE_PORTAL='0')
 launch(['Xvfb',':'+str(display_number),'-screen','0','1400x1000x24','-nolisten','tcp'],env)
 time.sleep(1)
 launch(['/snap/firefox/current/usr/lib/firefox/geckodriver','--allow-system-access','--host','127.0.0.1','--port',str(port),'--profile-root',str(root)],env)
 for n in range(100):
  try:call('GET','/status');break
  except Exception:time.sleep(.1)
 value=call('POST','/session',{'capabilities':{'alwaysMatch':{'browserName':'firefox','webSocketUrl':True,'moz:firefoxOptions':{'binary':'/snap/firefox/current/usr/lib/firefox/firefox','prefs':{'intl.accept_languages':'zh-CN,zh','browser.zoom.full':False,'accessibility.force_disabled':0,'browser.shell.checkDefaultBrowser':False}}}}})
 sid=value['sessionId'];prefix='/session/'+sid
 print('session created',value['capabilities']['browserVersion'])
 def js(script,*args):return call('POST',prefix+'/execute/sync',{'script':script,'args':list(args)})
 def wait(script):
  for n in range(200):
   value=js(script)
   if value:return value
   time.sleep(.1)
  raise RuntimeError('browser wait failed: '+script)
 def element(selector):return call('POST',prefix+'/element',{'using':'css selector','value':selector})['element-6066-11e4-a52e-4f735466cecf']
 def fill(selector,text):
  node=element(selector)
  call('POST',prefix+'/element/'+node+'/click',{})
  call('POST',prefix+'/actions',{'actions':[{'type':'key','id':'typing','actions':[{'type':'keyDown','value':'\ue009'},{'type':'keyDown','value':'a'},{'type':'keyUp','value':'a'},{'type':'keyUp','value':'\ue009'}]}]})
  call('POST',prefix+'/element/'+node+'/value',{'text':text})
  assert js('return document.querySelector(arguments[0]).value===arguments[1]',selector,text), 'native input replacement failed'
 def click_text(text,activate=True):
  if text=='退出登录':
   js('document.querySelector(".account-trigger").focus()')
   if js('return document.querySelector(".account-trigger").getAttribute("aria-expanded")!=="true"'): native_key('Return')
  if text=='关于应用':
   js('const d=document.querySelector("details.starter-tools-disclosure");if(d && !d.open){d.querySelector("summary").focus()}')
   if js('const d=document.querySelector("details.starter-tools-disclosure");return d && !d.open'): native_key('Return')
  wait('return [...document.querySelectorAll("button")].some(b=>(b.textContent.trim()==='+json.dumps(text)+' || b.getAttribute("aria-label")==='+json.dumps(text)+') && !b.disabled && b.getAttribute("aria-disabled")!=="true" && b.getClientRects().length)')
  js('[...document.querySelectorAll("button")].find(b=>(b.textContent.trim()===arguments[0] || b.getAttribute("aria-label")===arguments[0]) && b.getClientRects().length).focus()',text)
  native_key('Shift+Tab');time.sleep(.1);native_key('Tab');time.sleep(.1)
  shape=js('const b=document.activeElement,r=b.getBoundingClientRect();const overlaps=[...document.querySelectorAll("body *")].filter(e=>{if(e.contains(b)||b.contains(e))return false;const c=getComputedStyle(e),q=e.getBoundingClientRect();return c.position==="fixed" && c.visibility==="visible" && Number(c.opacity)>0 && q.width>0 && q.height>0 && q.left<r.right && q.right>r.left && q.top<r.bottom && q.bottom>r.top}).map(e=>{const q=e.getBoundingClientRect();return {x:q.x,y:q.y,width:q.width,height:q.height}});const hit=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);return {centreHitsButton:!!hit&&b.contains(hit),activeName:b.getAttribute("aria-label")||b.textContent.trim(),button:{x:r.x,y:r.y,right:r.right,bottom:r.bottom},viewport:innerWidth,viewportHeight:innerHeight,overlaps}')
  actions.append({'target':text,**shape})
  (root/'action-geometry-progress.json').write_text(json.dumps(actions,ensure_ascii=False,indent=2)+'\n')
  assert shape['activeName']==text,shape
  assert shape['centreHitsButton'], ('active action pointer obstruction',text,shape)
  assert not shape['overlaps'], ('fixed content covers active action',text,shape)
  assert shape['button']['x']>=0 and shape['button']['right']<=shape['viewport']+1,shape
  assert shape['button']['y']>=0 and shape['button']['bottom']<=shape['viewportHeight']+1,shape
  if activate:
   if text=='关于应用':
    # WebDriver's normal pointer click performs its own interception checks.
    # Retain the keyboard focus/centre geometry above, then actually click.
    node=call('GET',prefix+'/element/active')['element-6066-11e4-a52e-4f735466cecf']
    call('POST',prefix+'/element/'+node+'/click',{})
    actions[-1]['activation']='webdriver-pointer-click'
   else:native_key('Return')
 # Native X11 input and window sizing affect only this owned Xvfb display.
 x=ctypes.CDLL('libX11.so.6');xt=ctypes.CDLL('libXtst.so.6')
 x.XOpenDisplay.restype=ctypes.c_void_p;x.XOpenDisplay.argtypes=[ctypes.c_char_p]
 display=x.XOpenDisplay(env['DISPLAY'].encode())
 x.XDefaultRootWindow.argtypes=[ctypes.c_void_p];x.XDefaultRootWindow.restype=ctypes.c_ulong
 x.XQueryTree.argtypes=[ctypes.c_void_p,ctypes.c_ulong,ctypes.POINTER(ctypes.c_ulong),ctypes.POINTER(ctypes.c_ulong),ctypes.POINTER(ctypes.POINTER(ctypes.c_ulong)),ctypes.POINTER(ctypes.c_uint)]
 x.XFetchName.argtypes=[ctypes.c_void_p,ctypes.c_ulong,ctypes.POINTER(ctypes.c_char_p)]
 x.XSetInputFocus.argtypes=[ctypes.c_void_p,ctypes.c_ulong,ctypes.c_int,ctypes.c_ulong]
 class WindowAttributes(ctypes.Structure):
  _fields_=[(name,kind) for name,kind in [('x',ctypes.c_int),('y',ctypes.c_int),('width',ctypes.c_int),('height',ctypes.c_int),('border_width',ctypes.c_int),('depth',ctypes.c_int),('visual',ctypes.c_void_p),('root',ctypes.c_ulong),('class_',ctypes.c_int),('bit_gravity',ctypes.c_int),('win_gravity',ctypes.c_int),('backing_store',ctypes.c_int),('backing_planes',ctypes.c_ulong),('backing_pixel',ctypes.c_ulong),('save_under',ctypes.c_int),('colormap',ctypes.c_ulong),('map_installed',ctypes.c_int),('map_state',ctypes.c_int),('all_event_masks',ctypes.c_long),('your_event_mask',ctypes.c_long),('do_not_propagate_mask',ctypes.c_long),('override_redirect',ctypes.c_int),('screen',ctypes.c_void_p)]]
 class ClassHint(ctypes.Structure):
  _fields_=[('res_name',ctypes.c_char_p),('res_class',ctypes.c_char_p)]
 x.XGetClassHint.argtypes=[ctypes.c_void_p,ctypes.c_ulong,ctypes.POINTER(ClassHint)]
 x.XGetWindowAttributes.argtypes=[ctypes.c_void_p,ctypes.c_ulong,ctypes.POINTER(WindowAttributes)]
 x.XResizeWindow.argtypes=[ctypes.c_void_p,ctypes.c_ulong,ctypes.c_uint,ctypes.c_uint]
 x.XStringToKeysym.argtypes=[ctypes.c_char_p];x.XStringToKeysym.restype=ctypes.c_ulong
 x.XKeysymToKeycode.argtypes=[ctypes.c_void_p,ctypes.c_ulong];x.XKeysymToKeycode.restype=ctypes.c_uint
 x.XFlush.argtypes=[ctypes.c_void_p]
 xt.XTestFakeKeyEvent.argtypes=[ctypes.c_void_p,ctypes.c_uint,ctypes.c_int,ctypes.c_ulong]
 def browser_window(width=None):
  r=ctypes.c_ulong();parent=ctypes.c_ulong();children=ctypes.POINTER(ctypes.c_ulong)();count=ctypes.c_uint()
  x.XQueryTree(display,x.XDefaultRootWindow(display),ctypes.byref(r),ctypes.byref(parent),ctypes.byref(children),ctypes.byref(count))
  found=False
  for n in range(count.value):
   name=ctypes.c_char_p();x.XFetchName(display,children[n],ctypes.byref(name))
   attributes=WindowAttributes();hint=ClassHint()
   is_browser=x.XGetClassHint(display,children[n],ctypes.byref(hint)) and b'firefox' in (hint.res_class or b'').lower()
   if is_browser and x.XGetWindowAttributes(display,children[n],ctypes.byref(attributes)) and attributes.map_state==2 and attributes.width>100:
    if width:x.XResizeWindow(display,children[n],width,1000)
    x.XSetInputFocus(display,children[n],2,0);found=True
  x.XFlush(display)
  assert found, 'owned Firefox X11 window missing'
 def native_key(name):
  browser_window()
  if name=='Shift+Tab':
   shift=x.XKeysymToKeycode(display,x.XStringToKeysym(b'Shift_L'));tab=x.XKeysymToKeycode(display,x.XStringToKeysym(b'Tab'))
   for key,down in [(shift,1),(tab,1),(tab,0),(shift,0)]:xt.XTestFakeKeyEvent(display,key,down,0)
   x.XFlush(display);return
  code=x.XKeysymToKeycode(display,x.XStringToKeysym(name.encode()))
  xt.XTestFakeKeyEvent(display,code,1,0);xt.XTestFakeKeyEvent(display,code,0,0);x.XFlush(display)
 # Standard BiDi changes only the layout viewport; no devicePixelRatio override.
 def viewport(width,height=1000):
  program = r"""
const socket=new WebSocket(process.argv[1]);
const timer=setTimeout(()=>{socket.close();process.exit(1)},10000);
socket.onopen=()=>socket.send(JSON.stringify({id:1,method:'browsingContext.getTree',params:{maxDepth:0}}));
socket.onmessage=event=>{
 const message=JSON.parse(event.data);
 if(message.type==='error'){console.error(JSON.stringify(message));process.exit(1)}
 if(message.id===1){const current=message.result.contexts.find(c=>c.url.startsWith(process.argv[2]));if(!current)process.exit(1);socket.send(JSON.stringify({id:2,method:'browsingContext.setViewport',params:{context:current.context,viewport:{width:Number(process.argv[3]),height:Number(process.argv[4])}}}))}
 if(message.id===2){clearTimeout(timer);console.log(JSON.stringify(message));socket.close()}
};
"""
  subprocess.run(['node','--input-type=module','-e',program,value['capabilities']['webSocketUrl'],target['origins']['local'],str(width),str(height)],check=True,stdout=subprocess.PIPE,stderr=logs[0])
 call('POST',prefix+'/url',{'url':target['origins']['local']+'/#/starter/qualitytasks?tenant=alpha'})
 wait('return !!document.querySelector("input[placeholder]")')
 fill('input[placeholder="请输入用户名"]',personas['usernames']['alice'])
 fill('input[placeholder="请输入密码"]',personas['password'])
 js('[...document.querySelectorAll("button")].find(b=>b.textContent.includes("登") && b.textContent.includes("录")).click()')
 wait('return document.querySelector("#starter-main h1")?.textContent==="产品质量任务管理"')
 click_text('新建产品质量任务')
 wait('return !!document.querySelector("[role=dialog] input")')
 before=js('return getComputedStyle(document.querySelector("[role=dialog] label")).fontSize')
 call('POST',prefix+'/moz/context',{'context':'chrome'})
 native=js('gBrowser.selectedBrowser.fullZoom=1;gBrowser.selectedBrowser.textZoom=2;return {full:gBrowser.selectedBrowser.fullZoom,text:gBrowser.selectedBrowser.textZoom}')
 call('POST',prefix+'/moz/context',{'context':'content'})
 time.sleep(.5)
 after=js('return getComputedStyle(document.querySelector("[role=dialog] label")).fontSize')
 assert before=='14px' and after=='28px' and native=={'full':1,'text':2}, (before,after,native)
 (root/'font-calibration.json').write_text(json.dumps({'before':before,'after':after,'native':native}))
 geometry=[]
 for width in [1280,390,320]:
  viewport(width)
  browser_window()
  time.sleep(.5)
  shape=js('const rect=n=>{const r=n.getBoundingClientRect();return {x:r.x,y:r.y,right:r.right,bottom:r.bottom,width:r.width,height:r.height}};const d=[...document.querySelectorAll("[role=dialog]")].find(d=>d.querySelector("label") && d.getBoundingClientRect().height>0);return {requested:arguments[0],viewport:innerWidth,pageScrollWidth:document.documentElement.scrollWidth,font:getComputedStyle(d.querySelector("label")).fontSize,dialog:rect(d),labels:[...d.querySelectorAll("label")].map(l=>({text:l.textContent,box:rect(l),control:l.control?rect(l.control):null,wrapsControl:!!l.control&&l.contains(l.control)})),buttons:[...d.querySelectorAll("button")].map(b=>({text:b.textContent,box:rect(b)}))}',width)
  geometry.append(shape)
  assert shape['pageScrollWidth']<=width, ('page overflow',shape)
  assert shape['viewport']==width, ('native viewport clamped',width,shape['viewport'])
  (root/'geometry-progress.json').write_text(json.dumps(geometry,ensure_ascii=False,indent=2))
  (root/f'form-native200-{width}.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
  assert shape['dialog']['x']>=0 and shape['dialog']['right']<=shape['viewport']+1
  external=[label for label in shape['labels'] if label['control'] and not label['wrapsControl']]
  assert len(external)==4, ('all four business field labels must be measured',external)
  for label in external:assert label['box']['bottom']<=label['control']['y']+1, label
  header=js(r"""
  const d=[...document.querySelectorAll('[role=dialog]')].find(n=>n.querySelector('label')&&n.getClientRects().length),panel=d,title=d.querySelector('.el-drawer__title'),close=d.querySelector('button[aria-label="关闭此对话框"]');
  const box=n=>{const r=n.getBoundingClientRect();return{x:r.x,y:r.y,right:r.right,bottom:r.bottom,width:r.width,height:r.height}};
  const range=document.createRange();range.selectNodeContents(title);const text=[...range.getClientRects()].map(r=>({x:r.x,y:r.y,right:r.right,bottom:r.bottom}));
  return{panel:box(panel),clientWidth:panel.clientWidth,scrollWidth:panel.scrollWidth,close:box(close),icon:box(close.querySelector('svg')),text};
  """)
  (root/f'header-native200-{width}.json').write_text(json.dumps(header,ensure_ascii=False,indent=2)+'\n')
  assert header['scrollWidth']<=header['clientWidth'],('dialog horizontal overflow',header)
  assert header['icon']['x']>=header['panel']['x'] and header['icon']['right']<=header['panel']['right'],('close icon exceeds panel',header)
  assert header['close']['width']>=44 and header['close']['height']>=44,header
  for text in header['text']:
   assert not (text['x']<header['close']['right'] and text['right']>header['close']['x'] and text['y']<header['close']['bottom'] and text['bottom']>header['close']['y']),('title close overlap',header)
 # Native close activation is distinct from the existing Cancel and Save tasks.
 click_text('关闭此对话框')
 wait('return ![...document.querySelectorAll("[role=dialog]")].some(d=>d.getBoundingClientRect().height)')
 click_text('新建产品质量任务')
 # The ordinary page itself must reflow after the modal closes.
 click_text('取消')
 wait('return ![...document.querySelectorAll("[role=dialog]")].some(d=>d.getBoundingClientRect().height)')
 main_geometry=[]
 for width in [1280,390,320]:
  viewport(width);time.sleep(.3)
  click_text('新建产品质量任务',False)
  shape=js('return {viewport:innerWidth,scrollWidth:document.documentElement.scrollWidth,titleFont:getComputedStyle(document.querySelector("#starter-main h1")).fontSize}')
  main_geometry.append(shape)
  (root/'main-native200-progress.json').write_text(json.dumps(main_geometry,indent=2)+'\n')
  assert shape['viewport']==width and shape['scrollWidth']<=width,shape
  (root/f'main-native200-{width}.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
 (root/'main-native200.json').write_text(json.dumps(main_geometry,indent=2)+'\n')
 click_text('新建产品质量任务')
 wait('return !!document.querySelector("[role=dialog] input")')
 # Actual native keyboard editing and submission at textZoom=2.
 field='[role="dialog"] input[aria-label="任务的完整业务名称与编号说明（必填）"]'
 fill(field,'原生大字任务 N-006')
 time.sleep(3)
 native_key('Tab')
 time.sleep(3)
 click_text('保存')
 wait('return ![...document.querySelectorAll("[role=dialog]")].some(d=>d.getBoundingClientRect().height)')
 wait('return document.body.textContent.includes("原生大字任务 N-006")')
 time.sleep(2)
 (root/'normal-live-list-native200-320.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
 # Fault-injected-live: retain real authenticated GET, replace only its enum text
 # inside this test browser; the UI blocks submission and the real server also rejects it.
 js(r"""
 const proto=XMLHttpRequest.prototype,open=proto.open,send=proto.send;
 const text=Object.getOwnPropertyDescriptor(proto,'responseText');
 window.qualityMutations=[];
 proto.open=function(method,url,...rest){this.qualityMethod=method;this.qualityURL=String(url);return open.call(this,method,url,...rest)};
 Object.defineProperty(proto,'responseText',{configurable:true,get(){const original=text.get.call(this);if(this.qualityMethod==='GET'&&this.status===200&&/\/qualitytasks(\/[0-9a-f-]{36})?$/.test(this.qualityURL.split('?')[0])){const body=JSON.parse(original);if(Array.isArray(body.data)){window.qualityUnknownRecord=body.data[0];body.data=body.data.map(row=>({...row,status:'unexpected_native_key'}));return JSON.stringify(body)}if(body.data&&typeof body.data==='object'){body.data={...body.data,status:'unexpected_native_key'};return JSON.stringify(body)}}return original}});
 proto.send=function(body){if(this.qualityMethod==='PATCH'){const submitted=JSON.parse(body);this.addEventListener('load',()=>window.qualityMutations.push({submittedStatus:submitted.status,httpStatus:this.status}))}return send.call(this,body)};
 """)
 click_text('刷新数据')
 wait('return document.body.textContent.includes("unexpected_native_key")')
 # Row actions are in a per-record menu; the record page carries the visible Edit button.
 js('document.querySelector("a.starter-data-name").click()')
 wait('return !!document.querySelector("article.starter-detail-page")')
 wait('return document.activeElement.matches("article.starter-detail-page h2")')
 # Check the read-only badge separately from the form hint. A long enum key
 # can extend past its own container even if the document itself still fits.
 wait('return document.querySelector(".starter-detail-page .starter-status")?.textContent.includes("unexpected_native_key")')
 js('document.querySelector(".starter-detail-page .starter-status").scrollIntoView({block:"center"})')
 detail_bounds=js(r"""
 const article=document.querySelector('.starter-detail-page'), badge=article.querySelector('.starter-status'), box=badge.getBoundingClientRect()
 return {left:box.left,right:box.right,width:badge.clientWidth,scrollWidth:badge.scrollWidth,
         articleFits:article.scrollWidth<=article.clientWidth,documentFits:document.documentElement.scrollWidth<=innerWidth}
 """)
 (root/'unknown-detail-native200-320.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
 assert 0<=detail_bounds['left']<detail_bounds['right']<=320 and 0<detail_bounds['width']==detail_bounds['scrollWidth'], detail_bounds
 assert detail_bounds['articleFits'] and detail_bounds['documentFits'], detail_bounds
 click_text('编辑')
 wait('return [...document.querySelectorAll("p")].some(p=>p.textContent.includes("unexpected_native_key"))')
 wait('return document.querySelector("[role=dialog] .enum-hint")?.textContent.includes("unexpected_native_key")')
 wait('return document.querySelector("[role=dialog]").getAnimations({subtree:true}).every(a=>a.playState!=="running" || !Number.isFinite(a.effect.getTiming().iterations))')
 js('document.querySelector("[role=dialog] .enum-hint").scrollIntoView({block:"center"})')
 (root/'unknown-native200-320.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
 click_text('保存')
 wait('return [...document.querySelectorAll("[role=alert]")].some(n=>n.textContent.includes("当前任务的处理状态与异常说明"))')
 assert js('return window.qualityMutations.length')==0, 'unknown enum was submitted by UI'
 js('const r=window.qualityUnknownRecord;fetch("/api/starter/tenants/alpha/qualitytasks/"+r.id,{method:"PATCH",headers:{"Content-Type":"application/json","x-token":localStorage.getItem("token")},body:JSON.stringify({title:r.title,status:"unexpected_native_key",priority:r.priority,urgent:r.urgent,version:r.version})}).then(res=>window.nativeUnknownRejected=res.status)')
 wait('return window.nativeUnknownRejected===400')
 (root/'error-native200-320.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
 # The document can fit while an unbroken enum key overflows the drawer.
 fault_result=js(r"""
 const hint=document.querySelector('[role="dialog"] .enum-hint'), box=hint.getBoundingClientRect()
 return {layer:"fault-injected-live",mutations:window.qualityMutations,serverRejection:window.nativeUnknownRejected,
         unknownHint:hint.textContent,viewport:innerWidth,
         hintBounds:{left:box.left,right:box.right,width:hint.clientWidth,scrollWidth:hint.scrollWidth}}
 """)
 fault_result['detailBounds']=detail_bounds
 (root/'fault-result.json').write_text(json.dumps(fault_result,ensure_ascii=False,indent=2)+'\n')
 bounds=fault_result['hintBounds']
 assert 'unexpected_native_key' in fault_result['unknownHint'] and fault_result['viewport']==320, fault_result
 assert 0<=bounds['left']<bounds['right']<=320 and 0<bounds['width']==bounds['scrollWidth'], bounds
 click_text('取消')
 wait('return ![...document.querySelectorAll("[role=dialog]")].some(d=>d.getBoundingClientRect().height)')
 # About uses native focus containment and real keyboard scrolling at textZoom=2.
 about_geometry=[]
 original_url=js('return location.href')
 for width in [1280,390,320]:
  viewport(width);time.sleep(.3)
  if width==320:
   # Reproduce the original adjacent theme-hint -> About handoff with a real
   # pointer. Focus alone must not leave the preceding popper intercepting it.
   js('const d=document.querySelector("details.starter-tools-disclosure");if(d && !d.open)d.querySelector("summary").focus()')
   if js('const d=document.querySelector("details.starter-tools-disclosure");return d && !d.open'):native_key('Return')
   theme=element('button[aria-label^="切换主题"]')
   call('POST',prefix+'/actions',{'actions':[{'type':'pointer','id':'hint-handoff','parameters':{'pointerType':'mouse'},'actions':[{'type':'pointerMove','duration':0,'origin':{'element-6066-11e4-a52e-4f735466cecf':theme},'x':0,'y':0}]}]})
  click_text('关于应用')
  wait('return !!document.querySelector("dialog[open]")')
  shape=js('const d=document.querySelector("dialog[open]"),c=d.querySelector(".starter-about-content"),r=d.getBoundingClientRect();return {viewport:innerWidth,x:r.x,right:r.right,bottom:r.bottom,height:r.height,viewportHeight:innerHeight,font:getComputedStyle(c).fontSize,focus:document.activeElement.getAttribute("aria-label"),name:d.querySelector("h2").textContent,about:d.querySelector(".starter-about-content p")?.textContent||""}')
  assert shape.pop('name')==application['name']['zh-CN']
  assert shape.pop('about')==application['about']['zh-CN']
  assert shape['x']>=0 and shape['right']<=width+1 and shape['bottom']<=shape['viewportHeight']+1,shape
  assert shape['focus']=='关闭关于应用',shape
  js('document.querySelector("dialog[open] .starter-about-content").focus()')
  native_key('End')
  wait('const c=document.querySelector("dialog[open] .starter-about-content");return c.scrollTop+c.clientHeight>=c.scrollHeight-2')
  (root/f'about-native200-{width}.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
  about_geometry.append(shape)
  native_key('Escape')
  wait('return !document.querySelector("dialog[open]") && document.activeElement.getAttribute("aria-label")==="关于应用"')
  assert js('return location.href')==original_url
 (root/'about-native200.json').write_text(json.dumps(about_geometry,ensure_ascii=False,indent=2)+'\n')
 # Real access controls at the original viewport, still native full1/text2.
 # The module fixture deliberately keeps Alice a business user. Use its
 # independently provisioned zero-data Manager through the existing login UI.
 click_text('退出登录')
 wait('return !!document.querySelector(' + json.dumps('input[placeholder="请输入用户名"]') + ')')
 fill('input[placeholder="请输入用户名"]',personas['usernames']['manager'])
 fill('input[placeholder="请输入密码"]',personas['password'])
 js('[...document.querySelectorAll("button")].find(b=>b.textContent.includes("登") && b.textContent.includes("录")).click()')
 wait('return !!document.querySelector("#starter-main h1")')
 viewport(1280,720)
 call('POST',prefix+'/url',{'url':target['origins']['local']+'/#/starter/access?tenant=alpha'})
 wait('return document.querySelector("#starter-main h1")?.textContent==="角色与授权" && !!document.querySelector("[aria-label=角色列表] tbody tr")')
 # Element Plus mounts the hidden drawer close button before the drawer opens.
 # Exercise every initially enabled control when its owning surface is visible.
 buttons=js('return [...document.querySelectorAll("main button")].map((b,index)=>({index,enabled:!b.disabled&&b.getAttribute("aria-disabled")!=="true",label:b.getAttribute("aria-label")||b.textContent.trim(),visible:!!b.getClientRects().length,drawer:!!b.closest(".el-drawer")})).filter(b=>b.enabled)')
 access=[]
 for button in buttons:
  index=button['index']
  if not button['visible']:
   assert button['label']=='关闭此对话框' and button['drawer'],button
   click_text('新建角色')
   wait('const b=document.querySelectorAll("main button")['+str(index)+'];return b?.getAttribute("aria-label")==="关闭此对话框" && b.getClientRects().length && !b.closest(".el-drawer").getAnimations().length')
  js('document.querySelectorAll("main button")[arguments[0]].focus()',index)
  native_key('Shift+Tab');time.sleep(.1);native_key('Tab');time.sleep(.15)
  item=js('const b=document.querySelectorAll("main button")[arguments[0]],r=b.getBoundingClientRect(),p=b.closest(".starter-viewport").getBoundingClientRect(),h=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);return {name:b.getAttribute("aria-label")||b.textContent.trim(),focus:b===document.activeElement,top:r.top,bottom:r.bottom,portTop:p.top,portBottom:p.bottom,viewportBottom:innerHeight,centreHitsButton:!!h&&b.contains(h)}',index)
  access.append(item)
  (root/'access-native200-progress.json').write_text(json.dumps(access,ensure_ascii=False,indent=2)+'\n')
  assert item['focus'] and item['centreHitsButton'] and item['top']>=item['portTop'] and item['bottom']<=item['portBottom'] and abs(item['portBottom']-item['viewportBottom'])<=1,item
 (root/'access-native200.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
 result={'status':'passed','browser':value['capabilities']['browserVersion'],'nativeZoom':native,'beforeFont':before,'afterFont':after,'geometry':geometry,'actions':actions,'source':target['source'],'build':target['build'],'screenReader':'separate real Chrome/Orca verification required'}
 (root/'result.json').write_text(json.dumps(result,ensure_ascii=False,indent=2)+'\n')
 print('native text zoom and real CRUD completed; screen reader is a separate check')
 call('DELETE',prefix)
finally:
 if 'prefix' in locals():
  try:
   (root/'last-screen.png').write_bytes(base64.b64decode(call('GET',prefix+'/screenshot')))
   (root/'last-page.json').write_text(json.dumps(js('return {url:location.href,title:document.title,h1:document.querySelector("#starter-main h1")?.textContent,text:document.body.innerText}'),ensure_ascii=False))
  except Exception:pass
  try:call('DELETE',prefix)
  except Exception:pass
 for p in reversed(processes):
  if p.poll() is None:
   p.terminate()
   try:p.wait(timeout=5)
   except subprocess.TimeoutExpired:p.kill();p.wait(timeout=5)
 for f in logs:f.close()
 if 'runtime' in locals() and not os.environ.get('STARTER_NATIVE_RUNTIME'):shutil.rmtree(runtime)
