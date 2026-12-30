import {lstat} from 'node:fs/promises'
import {join} from 'node:path'
import {privateRoot,fail} from './core.mjs'

// Chromium needs space after this path for its singleton socket. No global fallback.
export async function checkNativeBrowserTemp(root){
 const directory=join(root,'tmp')
 const bytes=Buffer.byteLength(directory)
 if(bytes>60)fail('owned native browser temp root exceeds verified socket path budget ('+bytes+' bytes, maximum 60). Shorten STARTER_PREVIEW_HOME.')
 if(((await lstat(root)).mode & 0o700)!==0o700)fail('native browser state root requires owner mode 0700')
 const stat=await lstat(directory).catch(error=>{
  if(error.code!=='ENOENT')throw error
 })
 if(stat){
  await privateRoot(directory)
  if((stat.mode & 0o700)!==0o700)fail('native browser tmp requires owner mode 0700')
 }
 return directory
}

export async function nativeBrowserTemp(root){
 await privateRoot(root)
 const directory=await checkNativeBrowserTemp(root)
 await privateRoot(directory)
 return directory
}
