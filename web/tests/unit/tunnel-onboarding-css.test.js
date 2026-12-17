import test from 'node:test'
import assert from 'node:assert/strict'
import {readFile} from 'node:fs/promises'
import {createRequire} from 'node:module'
import {pathToFileURL} from 'node:url'
import {parse} from '@vue/compiler-sfc'
import config from '../../uno.config.js'
const {createGenerator}=await import(pathToFileURL(createRequire(import.meta.resolve('@unocss/vite')).resolve('@unocss/core')).href)
const {transform}=createRequire(import.meta.resolve('vite'))('lightningcss')
const file=new URL('../../src/view/starter/tunnel/OnboardingSteps.vue',import.meta.url)
async function generatedCSS(input){return(await(await createGenerator(config)).generate(input)).css}
const minify=css=>transform({filename:'generated.css',code:Buffer.from(css),minify:true})
test('onboarding CIDR native pattern decodes unchanged and real generated CSS survives production optimization',async()=>{
 const source=await readFile(file,'utf8'),{descriptor,errors}=parse(source)
 assert.deepEqual(errors,[])
 const patterns=[]
 function visit(node){
  if(node.tag==='input')for(const prop of node.props||[])if(prop.name==='pattern')patterns.push(prop.value.content)
  for(const child of node.children||[])visit(child)
 }
 visit(descriptor.template.ast)
 assert.deepEqual(patterns,['[0-9A-Fa-f:.]+/[0-9]{1,3}'])
 const native=new RegExp('^(?:'+patterns[0]+')$','v')
 for(const value of ['127.0.0.1/32','::1/128'])assert.equal(native.test(value),true)
 assert.equal(native.test('not-a-network'),false)
 const css=await generatedCSS(source)
 assert.doesNotThrow(()=>minify(css))
})
test('unencoded CIDR character class is the isolated CSS failure while real arbitrary utilities remain supported',async()=>{
 const source=await readFile(file,'utf8'),unencoded=source.replace('pattern="[0-9A-Fa-f&#58;.]+/[0-9]{1,3}"','pattern="[0-9A-Fa-f:.]+/[0-9]{1,3}"')
 const broken=await generatedCSS(unencoded)
 assert.throws(()=>minify(broken),SyntaxError)
 assert.doesNotThrow(()=>minify(''))
 const valid=await(await createGenerator(config)).generate(new Set(['p-4','[color:red]']))
 assert.equal(valid.matched.has('p-4'),true);assert.equal(valid.matched.has('[color:red]'),true)
 assert.doesNotThrow(()=>minify(valid.css))
})
