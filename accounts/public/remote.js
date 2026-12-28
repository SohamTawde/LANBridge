'use strict';

// Keep private CryptoKeys in this client's origin. Only public keys and
// encrypted envelopes cross the account API. Never sample the local clipboard.
const bridgeCrypto = (() => {
  const curve = {name: 'ECDH', namedCurve: 'P-256'};
  const encode = bytes => btoa(String.fromCharCode(...new Uint8Array(bytes)));
  const decode = value => Uint8Array.from(atob(value), c => c.charCodeAt(0));
  const utf8 = text => new TextEncoder().encode(text);

  async function identity(id) {
    const db = await new Promise((resolve, reject) => {
      const open = indexedDB.open('lanbridge-remote-v1', 1);
      open.onupgradeneeded = () => open.result.createObjectStore('sessions');
      open.onsuccess = () => resolve(open.result);
      open.onerror = () => reject(open.error);
    });
    try {
      // Add only if absent, including when two tabs start together.
      const candidate = await crypto.subtle.generateKey(curve, false, ['deriveBits']);
      const entry = await new Promise((resolve, reject) => {
        const tx = db.transaction('sessions', 'readwrite');
        const store = tx.objectStore('sessions');
        const lookup = store.get(id);
        lookup.onsuccess = () => {
          if (!lookup.result) store.add({pair:candidate, created:Date.now()}, id);
        };
        const cursor = store.openCursor();
        cursor.onsuccess = () => {
          const item = cursor.result;
          if (!item) return;
          if (item.key !== id && item.value.created < Date.now()-31*86400000) item.delete();
          item.continue();
        };
        tx.oncomplete = () => resolve(lookup.result?.pair || candidate);
        tx.onabort = () => reject(tx.error);
      });
      const key = encode(await crypto.subtle.exportKey('raw', entry.publicKey));
      return {id, key, privateKey:entry.privateKey};
    } finally { db.close(); }
  }

  async function channel(local, peer, from, to, nonce) {
    const pub = await crypto.subtle.importKey('raw', decode(peer.remoteKey), curve, false, []);
    const bits = new Uint8Array(await crypto.subtle.deriveBits({name:'ECDH',public:pub}, local.privateKey, 256));
    const base = await crypto.subtle.importKey('raw', bits, 'HKDF', false, ['deriveKey']);
    bits.fill(0);
    const context = utf8(JSON.stringify(['LANBridge/remote/1',from,to]));
    const key = await crypto.subtle.deriveKey({name:'HKDF',hash:'SHA-256',salt:nonce,info:context},
      base, {name:'AES-GCM',length:256}, false, ['encrypt','decrypt']);
    return {key, params:{name:'AES-GCM',iv:nonce,additionalData:context}};
  }

  async function seal(local, peer, text) {
    const bytes = utf8(text);
    if (!bytes.length || bytes.length>16384) throw Error('Use up to 16 KB of text.');
    const nonce = crypto.getRandomValues(new Uint8Array(12));
    const {key,params} = await channel(local,peer,local.id,peer.id,nonce);
    const encrypted = await crypto.subtle.encrypt(params,key,bytes);
    return {to:peer.id,receiverKey:peer.remoteKey,nonce:encode(nonce),ciphertext:encode(encrypted)};
  }

  async function open(local, peer, clip) {
    if (peer.id !== clip.from) throw Error('Sender changed');
    const {key,params} = await channel(local,peer,peer.id,local.id,decode(clip.nonce));
    const bytes = await crypto.subtle.decrypt(params,key,decode(clip.ciphertext));
    return new TextDecoder('utf-8',{fatal:true}).decode(bytes);
  }
  return {identity,seal,open,utf8};
})();

function createRemoteBridge({request,run,devices,shell,native}) {
  const el = id => document.getElementById('rb-'+id);
  const root = document.getElementById('remote-bridge');
  const target = el('target'), text = el('text'), send = el('send');
  let local, peers=[], received, timer, version=0, pending=false;
  function status(message='',error=false){
    el('status').textContent=message;
    el('status').classList.toggle('error',error);
  }
  function enabled(){
    const bytes=bridgeCrypto.utf8(text.value).length;
    el('size').textContent=bytes>1023?(bytes/1024).toFixed(1)+' KB':bytes+' B';
    el('size').classList.toggle('error',bytes>16384);
    send.disabled=pending||!local||!target.value||!bytes||bytes>16384;
  }
  function clearReceived(){
    clearTimeout(timer);
    received=null;
    el('preview').textContent='';
    el('incoming').hidden=true;
  }
  function reset(){
    version++;
    local=null;peers=[];
    clearReceived();status();
    text.value='';target.replaceChildren();
    root.hidden=true;
    enabled();
  }
  function showTargets(){
    const prior=target.value;
    const choices=peers.map(p=>[p.label+' · '+(p.active?'Online':'Offline'),p.id]);
    const signature=JSON.stringify(choices);
    if(target.dataset.choices!==signature || !target.options.length){
      target.dataset.choices=signature;
      target.replaceChildren(...choices.map(([title,id])=>new Option(title,id)));
      if(!choices.length)target.add(new Option('No other device',''));
      else if(peers.some(p=>p.id===prior))target.value=prior;
      else if(prior||choices.length>1){target.add(new Option('Choose device',''),0);target.value=''}
    }
    target.disabled=!choices.length;
    el('hint').textContent=!peers.length?'Open Remote Bridge on your other device. Sign in with the same account and confirm it.':
      peers.find(p=>p.id===target.value)?.active===false?'Open Remote Bridge there within 10 minutes to receive this clip.':'';
    enabled();
  }
  function countdown(){
    const seconds=Math.ceil((Date.parse(received.until)-Date.now())/1000);
    if(!(seconds>0)){clearReceived();status('Clip expired.');return}
    el('time').textContent=Math.floor(seconds/60)+':'+String(seconds%60).padStart(2,'0')+' left';
    timer=setTimeout(countdown,1000);
  }
  async function update(current,rows){
    const stamp=version;
    if(!shell.open)return;
    root.hidden=false;
    try{
      if(local?.id!==current.id){
        const identity=await bridgeCrypto.identity(current.id);
        if(stamp!==version||!shell.open)return;
        local=identity;
      }
      if(current.remoteKey && current.remoteKey!==local.key)throw Error('Identity changed');
      if(!current.remoteKey)await request('remote-key','PUT',{key:local.key});
    }catch(error){
      if(stamp!==version)return;
      local=null;peers=[];clearReceived();showTargets();
      status(error instanceof DOMException?'Device storage unavailable. Enable site storage, then reopen Remote Bridge.':
        error.message==='Identity changed'?'Device key changed. Sign out and sign in again to reconnect.':'Could not prepare this device. Refresh to try again.',true);
      return;
    }
    if(stamp!==version||!shell.open)return;
    peers=rows.filter(p=>p.trusted&&!p.current&&p.remoteKey);
    showTargets();
    const clip=current.inbox;
    const peer=peers.find(p=>p.id===clip?.from);
    if(!clip||!peer||Date.parse(clip.until)<=Date.now()){
      if(received)status('Clip no longer available.');
      clearReceived();return;
    }
    if(received?.id===clip.id)return;
    clearReceived();
    let value;
    try{value=await bridgeCrypto.open(local,peer,clip)}
    catch{if(stamp===version)status('Could not verify the received text.',true);return}
    if(stamp!==version||!shell.open)return;
    received=clip;
    el('sender').textContent='From '+peer.label;
    el('preview').textContent=value;
    el('incoming').hidden=false;
    status('Text received. Copy it when ready.');
    countdown();
  }
  text.oninput=()=>{status();enabled()};
  target.onchange=()=>{status();showTargets()};
  el('refresh').onclick=()=>run(devices);
  el('paste').onclick=async()=>{
    const stamp=version;
    try{
      const value=native?AccountHost.pasteText():window.runtime?.ClipboardGetText?
        await window.runtime.ClipboardGetText():await navigator.clipboard.readText();
      if(stamp!==version)return;
      if(value===null||bridgeCrypto.utf8(value).length>16384)return status('Use up to 16 KB of text.',true);
      if(!value)return status('Copy some text first.',true);
      text.value=value;text.oninput();text.focus();
    }catch{status('Use the paste command in the text box.',true)}
  };
  send.onclick=()=>run(async()=>{
    const peer=peers.find(p=>p.id===target.value);
    if(!peer||send.disabled)return;
    const stamp=version, draft=text.value;
    pending=true;enabled();status('Sending…');
    try{
      const payload=await bridgeCrypto.seal(local,peer,draft);
      if(stamp!==version||!shell.open)return;
      await request('remote-clip','POST',payload);
      if(stamp!==version)return;
      if(text.value===draft)text.value='';
      status('Sent to '+peer.label+'. Available for 10 minutes.');
    }catch{if(stamp===version)status('Could not send. Refresh devices and try again.',true)}
    finally{pending=false;enabled()}
  });
  el('copy').onclick=async()=>{
    if(!received||Date.parse(received.until)<=Date.now())return clearReceived();
    const value=el('preview').textContent;
    try{
      if(native){if(!AccountHost.copyText(value))throw Error()}
      else if(window.runtime?.ClipboardSetText){if(await window.runtime.ClipboardSetText(value)===false)throw Error()}
      else await navigator.clipboard.writeText(value);
      status('Copied to this device.');
    }catch{status('Select the text and copy it manually.',true)}
  };
  el('dismiss').onclick=()=>run(async()=>{
    if(!received)return;
    const id=received.id;
    try{await request('remote-clip','DELETE',{id});clearReceived();status('Clip dismissed.')}
    catch{await devices();status('Inbox refreshed. Check the latest clip.')}
  });
  return {reset,update};
}
