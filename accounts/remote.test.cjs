'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {webcrypto} = require('node:crypto');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

// Run the actual bundled client without a DOM, network or native clipboard.
const source=fs.readFileSync(path.join(__dirname,'public','remote.js'),'utf8');
const client=vm.runInNewContext(source+'\nbridgeCrypto',{crypto:webcrypto,TextEncoder,TextDecoder,btoa,atob});

async function device(id){
  const pair=await webcrypto.subtle.generateKey({name:'ECDH',namedCurve:'P-256'},false,['deriveBits']);
  const remoteKey=Buffer.from(await webcrypto.subtle.exportKey('raw',pair.publicKey)).toString('base64');
  return {id,privateKey:pair.privateKey,remoteKey};
}

test('remote text is addressed to the selected session and preserves Unicode',async()=>{
  const pc=await device('pc'),phone=await device('phone'),other=await device('other');
  const text='Clipboard ✓\nनमस्कार 🖊️ <hello>';
  const packet=await client.seal(pc,phone,text);
  assert.equal(packet.to,phone.id);
  assert.equal(packet.receiverKey,phone.remoteKey);
  assert.equal(Object.hasOwn(packet,'text'),false);
  assert.equal(Buffer.from(packet.nonce,'base64').length,12);
  const clip={from:pc.id,...packet};
  assert.equal(await client.open(phone,pc,clip),text);
  await assert.rejects(client.open(other,pc,clip));
  await assert.rejects(client.open(phone,other,clip));
  await assert.rejects(client.open({...phone,id:'different'},pc,clip));
  const reply=await client.seal(phone,pc,'reply');
  assert.equal(await client.open(pc,phone,{from:phone.id,...reply}),'reply');
});

test('clipboard size limit counts encoded bytes',async()=>{
  const pc=await device('pc'),phone=await device('phone');
  await assert.rejects(client.seal(pc,phone,''));
  const limit='☀'.repeat(5461)+'a';
  const packet=await client.seal(pc,phone,limit);
  assert.equal(Buffer.from(packet.ciphertext,'base64').length,16384+16);
  await assert.rejects(client.seal(pc,phone,limit+'a'));
});

test('the panel removes expired text even when disconnected and clears drafts on close',async()=>{
  const pc=await device('pc'), phone=await device('phone');
  const nodes=new Map();
  function element(id){
    if(!nodes.has(id))nodes.set(id,{
      classList:{toggle(){}}, options:[], value:'',
      replaceChildren(...options){this.options=options;this.value=options[0]?.value||''},
      dataset:{}
    });
    return nodes.get(id);
  }
  let now=Date.now(), tick;
  const {createRemoteBridge:create,bridgeCrypto}=vm.runInNewContext(source+'\n({createRemoteBridge,bridgeCrypto})',{
    crypto:webcrypto,TextEncoder,TextDecoder,btoa,atob,
    document:{getElementById:element},
    Option:class {constructor(title,value){this.value=value}},
    Date:class extends Date {static now(){return now}},
    setTimeout:cb=>{tick=cb},clearTimeout:()=>{tick=null}
  });
  // Use in-memory keys here so the test needs no IndexedDB or active session.
  bridgeCrypto.identity=async()=>({...phone,key:phone.remoteKey});
  const panel=create({shell:{open:true}});
  const packet=await client.seal(pc,phone,'temporary text');
  const inbox={...packet,from:pc.id,id:'clip',until:new Date(now+600000).toISOString()};
  await panel.update({...phone,inbox},[{...pc,trusted:true,label:'PC'}]);
  assert.equal(element('rb-preview').textContent,'temporary text');
  assert.equal(element('rb-time').textContent,'10:00 left');
  now+=600000;
  tick();
  assert.equal(element('rb-incoming').hidden,true);
  assert.equal(element('rb-preview').textContent,'');
  element('rb-text').value='unsent';
  panel.reset();
  assert.equal(element('rb-text').value,'');
  assert.equal(element('remote-bridge').hidden,true);
});
