'use strict';
(() => {
 const el=id=>document.getElementById(id);
 const {native,ink,trigger,shell,confirm,show,setTrigger}=accountPanel;
 const panel=el('cloud'),login=el('cloud-login'),desktop=window.go?.main?.Desktop;
 const label=native?'Android':desktop?'Windows':/Android/i.test(navigator.userAgent)?'Mobile browser':'Browser';
 let me=null,revision=0,busy=false,avatar='ink',lastDevices='',timer,initial=false;
 const say=t=>{el('cloud-status').textContent=t;};
 const remote=createRemoteBridge({request,run,devices,shell,native});
 const sync=ink ? createSync(request,run,()=>me,confirm):null;
 function showSyncIntro(visible){
   el('sync-intro').hidden=!visible;
   el('sync-settings').hidden=visible;
   el('setup-sync').setAttribute('aria-expanded',String(!visible));
 }
 if(ink){
   el('back-to-notes').onclick=()=>shell.close();
   el('setup-sync').onclick=()=>{showSyncIntro(false);el('sync-key').focus()};
 }
 let googleEnabled=false,googleRun=0,cancelGoogle=null;
 function googleControls(){
   el('google-login').hidden=!googleEnabled;
   const linked=!!me?.googleLinked, only=!!me?.googleOnly;
   el('google-link').hidden=!googleEnabled||linked;
   el('google-unlink').hidden=!googleEnabled||!linked||only;
   el('erase-key').parentElement.hidden=only;
   el('cloud-password').textContent=only?'Set password with Google':'Change password';
   el('cloud-erase').textContent=only?'Delete account with Google':'Delete account';
   el('google-description').hidden=!googleEnabled&&!linked;
   el('google-description').textContent=only?'Google sign-in is active. Set a password before disconnecting Google.':linked?'Google is linked. To disconnect it, enter your current password.':'Enter your current password before linking Google.';
 }
 function androidIdentity(client,nonce){
   return new Promise((resolve,reject)=>{
     const id=crypto.randomUUID();
     const timeout=setTimeout(()=>{delete window['cb'+id];reject(Error('Google sign-in timed out.'))},240000);
     window['cb'+id]=token=>{clearTimeout(timeout);delete window['cb'+id];resolve(token)};
     AccountHost.google(id,client,nonce);
   });
 }
 function chooseUsername(name){
   const dialog=el('google-enroll'),field=el('google-username');
   const suggestion=(name||'').normalize('NFKD').toLowerCase().replace(/[^a-z0-9]/g,'').slice(0,32);
   field.value=suggestion.length>=3?suggestion:'';
   el('setup-cancel').onclick=()=>dialog.close('cancel');
   dialog.classList.toggle('night',shell.classList.contains('night'));
   dialog.returnValue='';dialog.showModal();
   return new Promise(resolve=>{dialog.onclose=()=>{
     const username=dialog.returnValue==='create'?field.value:'';
     field.value='';
     if(dialog.returnValue==='existing'){
       tab(false);
       say('Sign in with your password, then choose Link Google account under Security & privacy.');
       requestAnimationFrame(()=>login.elements.username.focus());
     }
     resolve(username);
   }});
 }
 async function googleFlow(action,deviceCode=''){
   const device=login.elements.device.value.trim()||label;
   const password=el('erase-key').value, replacement=el('change-key').value;
   el('change-key').value=el('erase-key').value='';
   login.elements.password.value=el('repeat-key').value='';
   if(action==='link'&&!password)throw Error('Enter your current password before linking Google.');
   if(action==='password'&&replacement.trim().length<15)throw Error('Enter a new password of at least 15 characters.');
   if(action==='erase'&&!await confirm('Delete this account and its saved copies? Confirm with the linked Google account.'))return;
   const platform=native?'android':desktop?.GoogleSignIn?'desktop':'web';
   const popup=platform==='web'?window.open('about:blank','_blank','popup,width=510,height=680'):null;
   if(platform==='web'&&!popup)throw Error('Allow pop-ups for Google sign-in, then try again.');
   if(popup)popup.opener=null;
   const stamp=++googleRun;
   let cancelled=false;
   const stop=new Promise(resolve=>{cancelGoogle=()=>{cancelled=true;resolve(null)}});
   const invalid=()=>cancelled||googleRun!==stamp||!shell.open;
   el('google-wait').hidden=false;
   say('');
   try{
    const start=platform==='desktop'?
     await Promise.race([desktop.GoogleSignIn(me?.username||'',action,device,action==='link'?password:''),stop]):
     await request('google-start','POST',{action,platform,device,password:action==='link'?password:''});
    if(invalid())return;
    if(!start?.ticket)throw Error(start?.status===429?'Too many attempts. Try again later.':'Google sign-in cancelled or unavailable. Check your credentials.');
    const data={ticket:start.ticket};
    if(action==='confirm')data.deviceCode=deviceCode;
    if(platform==='web'){
      const url=new URL(start.url);
      if(url.origin!=='https://accounts.google.com'||url.pathname!=='/o/oauth2/v2/auth')throw Error('Invalid sign-in address.');
      popup.location.replace(url.href);
    }else if(native){
      data.token=await Promise.race([androidIdentity(start.client,start.nonce),stop]);
      if(invalid())return;
      if(!data.token)throw Error('Sign-in cancelled or unavailable. Check Google Play services and the Google account on this phone.');
    }else data.code=start.code;
    if(action==='password')data.replacement=replacement;
    const end=Date.now()+290000;
    let result;
    do{
      if(platform==='web')await Promise.race([new Promise(r=>setTimeout(r,2100)),stop]);
      if(invalid())return;
      if(Date.now()>end)throw Error('Google sign-in expired. Try again.');
      result=await request('google-finish','POST',data);
    }while(result?.pending);
    if(invalid())return;
    el('google-wait').hidden=true;
    if(action==='confirm')return true;
    if(result?.enroll){
      const username=await chooseUsername(result.name);
      if(!username||invalid())return;
      await request('google-enroll','POST',{ticket:result.enroll,username});
    }
    if(action==='password'||action==='erase'){
      clear();tab(false);say(action==='erase'?'Account deleted. Local data stays here.':'Password set. Sign in again.');
      return;
    }
    await load();
    el('user-avatar').closest('section').classList.add('signed-in');
    say(action==='link'?'Google account linked.':'Signed in with Google.');
   }finally{
     cancelGoogle=null;el('google-wait').hidden=true;
     if(popup&&!popup.closed)popup.close();
   }
 }
 el('google-cancel').onclick=()=>{cancelGoogle?.();say('Sign-in cancelled.')};
 el('google-login').onclick=()=>run(()=>googleFlow('login'));
 el('google-link').onclick=()=>run(()=>googleFlow('link'));
 el('google-unlink').onclick=()=>run(async()=>{
   const password=el('erase-key').value;el('erase-key').value='';
   if(!password)throw Error('Enter your current password first.');
   if(!await confirm('Disconnect Google and sign out on all devices? You can still use your password.'))return;
   await request('google-unlink','POST',{password});clear();tab(false);say('Google disconnected. Sign in with your password.');
 });
 function clear(){
   remote.reset();
   dismissReview();seenSignins.clear();
   hideCode();offered='';enter.hidden=reveal.hidden=true;expired=false;
   sync?.pause(); clearInterval(timer); me=null;googleControls();lastDevices='';initial=false;
   login.reset();login.elements.device.value=label;
   el('cloud-signed').hidden=true;login.hidden=false;
   for(const id of ['change-key','erase-key','device-labels','remote-key','remote-confirm','repeat-key','profile-name'])if(el(id))el(id).value='';
   el('session-list').replaceChildren();el('cloud-user').textContent=el('cloud-handle').textContent='';
   el('session-alert').hidden=true;
   el('edit-profile').hidden=true;
   el('user-avatar').textContent='';
   setTrigger();
   say('');
 }
 async function request(route,method='GET',payload){
   const path='/api/'+route;
   const owner=me?.username||'';
   const data=payload?JSON.stringify(payload):'';
   let response;
   if(desktop?.Account){
     response=await desktop.Account(route,method,owner,data);
   }else if(native){
     response=await new Promise((resolve,reject)=>{
       const id=crypto.randomUUID();
       const t=setTimeout(()=>{delete window['cb'+id];reject(Error('Connection timed out.'));},46000);
       window['cb'+id]=r=>{clearTimeout(t);delete window['cb'+id];resolve(r)};
       AccountHost.call(id,route,method,owner,data);
     });
   }else{
     const headers={'X-Requested-With':panel.dataset.app,'Content-Type':'application/json'};
     if(owner)headers['X-Account']=owner;
     const r=await fetch(path,{method,headers,body:data||undefined,mode:'same-origin',redirect:'error',cache:'no-store'});
     response={status:r.status,body:await r.text()};
   }
   const {status,body}=response;
   if(route==='google-finish'&&payload?.deviceCode&&status===403)throw Error('Check the other device’s code and use the same Google account.');
   if(route.startsWith('google-')&&status>=400){
     if(status===409)throw Error(route==='google-enroll'?'Username taken or Google already linked. Try again.':'That Google identity is already linked.');
     if(status===401||status===403)throw Error('Google sign-in cancelled or not verified. Check the account and try again.');
     if(status===404)throw Error('Google sign-in is unavailable.');
   }
   if(status===401 && route==='session')return null;
   if(status===401 && !['erase','password','confirm-pair'].includes(route))clear();
   if(status===403 && route.startsWith('remote-'))throw Error('This device is unavailable. Refresh and choose a confirmed device.');
   if(status===403 && !['verify-device','confirm-pair','refresh-code'].includes(route) && me)clear();
   if(status===204)return null;
   if(status===200)return JSON.parse(body);
   const msg={400:'Check the format and length of your entries.',401:'Check your credentials or sign in again.',
    403:['verify-device','confirm-pair'].includes(route)?'Use a current code from the other device.':'Access denied. Check your account.',
    409:route==='register'?'Username unavailable.':'Changed elsewhere. Refresh and try again.',
    413:'This copy exceeds the storage limit.',429:'Too many requests. Try again in a minute.'};
   throw Error(msg[status]||'Cannot reach the account service. Your local data is safe.');
 }
 async function run(task,silent=false){
   if(busy)return;
   busy=true;
   if(!silent){panel.inert=true;say('Working…')}
   try{await task()}catch(e){say(e instanceof TypeError?'Account service unavailable. Try again later.':e.message)}
   finally{if(el('cloud-status').textContent==='Working…')say('');panel.inert=false;busy=false}
 }
 function button(title,fn){
   const b=document.createElement('button');b.textContent=title;b.onclick=()=>run(fn);return b;
 }
 const avatars={ink:['✎','#ccbdff'],sun:['☀','#ffe27b'],leaf:['❧','#85e2bf'],sky:['☁','#98d7ff'],rose:['♥','#ffa8bb'],plum:['✦','#dbadfa']};
 function drawProfile(){
   const p=me.profile||{};
   el('cloud-user').textContent=p.name||me.username;
   el('cloud-handle').textContent='@'+me.username;
   el('profile-name').value=p.name||me.username;
   avatar=p.avatar||'ink';
   if(me.photo?.startsWith('data:image/jpeg;base64,'))avatars.google=['G','#fff'];else delete avatars.google;
   if(!Object.hasOwn(avatars,avatar))avatar='ink';
   const showPhoto=node=>{const image=document.createElement('img');image.alt='Google profile';image.src=me.photo;node.replaceChildren(image)};
   const a=el('user-avatar');a.textContent=avatars[avatar][0];a.style.background=avatars[avatar][1];
   if(avatar==='google')showPhoto(a);
   setTrigger(p.name||me.username);
   el('avatars').replaceChildren();
   for(const [key,[icon,bg]] of Object.entries(avatars)){
     const b=document.createElement('button');b.textContent=icon;b.style.background=bg;b.setAttribute('aria-label',key);if(key==='google')showPhoto(b);
     b.setAttribute('aria-pressed',avatar===key);
     b.onclick=()=>{avatar=key;for(const item of el('avatars').children)item.setAttribute('aria-pressed',item===b)};
     el('avatars').append(b);
   }
 }
 el('profile-toggle').onclick=()=>el('edit-profile').hidden=!el('edit-profile').hidden;
 el('profile-save').onclick=()=>run(async()=>{
   const p={name:el('profile-name').value.trim(),avatar};
   await request('profile','PUT',p);me.profile=p;drawProfile();el('edit-profile').hidden=true;say('Profile updated.');
 });
 // Only the device being confirmed receives the short-lived code. Keep it
 // out of account history, notification text and persistent storage.
 const codeBox=el('signin-code'),digits=el('signin-digits'),reveal=el('show-signin-code');
 const enter=el('enter-signin-code'),pass=el('review-password');
 let expired=false;
 let offered='',expiry,watch;
 function hideCode(){
   clearTimeout(expiry);clearInterval(watch);
   digits.replaceChildren();digits.setAttribute('aria-label','Sign-in code');
   if(codeBox.open)codeBox.close();
 }
 codeBox.onclose=()=>{if(!codeBox.open)hideCode()};
 function showCode(current){
   if(!shell.open||review.open||codeBox.open||!/^\d{6}$/.test(current.code||''))return;
   const remaining=Date.parse(current.created)+600000-Date.now();
   if(!(remaining>0))return;
   offered=current.id;
   // Android WebView collapses the visual digit tiles to the group's accessible name.
   digits.setAttribute('aria-label','Sign-in code '+Array.from(current.code).join(' '));
   digits.replaceChildren(...Array.from(current.code,digit=>{
     const tile=document.createElement('span');tile.textContent=digit;return tile;
   }));
   codeBox.classList.toggle('night',shell.classList.contains('night'));
   codeBox.showModal();
   expiry=setTimeout(()=>{
     hideCode();expired=true;reveal.textContent='Get a new code';
     el('session-alert').textContent='Your code expired. Get a new one or enter the code from your other device.';
   },remaining);
   watch=setInterval(()=>{if(!document.hidden&&codeBox.open)run(devices,true)},5000);
 }
 reveal.onclick=()=>run(async()=>{
   if(expired)await request('refresh-code','POST',{});
   offered='';await devices();
 });
 enter.onclick=el('enter-other-code').onclick=()=>{hideCode();reviewSignIn()};
 // A confirmed device can review a sign-in without finding the device list.
 // Dismissing the prompt leaves the device unconfirmed and allows manual retry.
 const review=el('review-signin'),codeInput=el('review-code'),seenSignins=new Set();
 let reviewing='',reviewTimeout;
 const freshSignIn=d=>!d.trusted&&Date.now()-Date.parse(d.created)<600000;
 function dismissReview(){
   clearTimeout(reviewTimeout);
   reviewing='';codeInput.value='';pass.value='';
   if(review.open)review.close();
 }
 review.onclose=()=>{if(!review.open)dismissReview()};
 function reviewSignIn(device=null){
   if(review.open||!me||(device&&!freshSignIn(device)))return;
   const pair=!device,google=pair&&me.googleLinked&&googleEnabled;
   reviewing=pair?'pair':device.id;
   if(device)seenSignins.add(device.id);
   el('review-title').textContent=pair?'Confirm both devices':'Confirm a new sign-in';
   el('review-instructions').hidden=pair;
   el('pair-instructions').hidden=!pair;
   el('pair-instructions').textContent=google?
     'Enter the six digits on your other device. Then verify with the same Google account to confirm both devices.':
     'Enter the six digits on your other device and your account password. Only confirm devices you own.';
   el('review-device').textContent=device?.label||'';
   pass.required=pair&&!google;
   el('review-password-label').hidden=!pass.required;
   el('review-submit').textContent=google?'Verify with Google':'Confirm';
   el('review-message').textContent='';
   codeInput.value='';pass.value='';
   review.classList.toggle('night',shell.classList.contains('night'));
   review.showModal();codeInput.focus();
   if(device)reviewTimeout=setTimeout(()=>{dismissReview();say('Ask the other device to get a new code.')},Date.parse(device.created)+600000-Date.now());
 }
 el('review-later').onclick=()=>{if(reviewing==='pair')cancelGoogle?.();dismissReview()};
 review.oncancel=()=>{if(reviewing==='pair')cancelGoogle?.()};
 codeInput.oninput=()=>{codeInput.value=codeInput.value.replace(/[^0-9]/g,'').slice(0,6)};
 review.querySelector('form').onsubmit=e=>{
   e.preventDefault();
   if(!reviewing||busy)return;
   const id=reviewing,code=codeInput.value;
   if(!/^[0-9]{6}$/.test(code))return;
   run(async()=>{
     el('review-submit').disabled=true;
     try{
       if(id==='pair'){
         if(pass.required){
           await request('confirm-pair','POST',{deviceCode:code,password:pass.value});
         }else{
           el('review-message').textContent='Waiting for Google verification…';
           if(!await googleFlow('confirm',code)){
             el('review-message').textContent='Verification cancelled. You can try again.';
             return;
           }
         }
       }else await request('verify-device','POST',{id,code});
       dismissReview();
       await devices();
       say(id==='pair'?'Both devices confirmed.':'Sign-in confirmed.');
     }catch(error){
       if(!review.open)throw error;
       codeInput.value='';codeInput.focus();
       el('review-message').textContent=error instanceof TypeError?'Could not connect. Try again.':error.message;
     }finally{pass.value='';el('review-submit').disabled=false}
   },true);
 };
 async function devices(){
   await request('presence','POST',{});
   const rows=await request('devices');
   const ids=rows.map(d=>d.id).join(',');
   const current=rows.find(d=>d.current);
   const alert=el('session-alert');
   if(!current)throw Error('Sign in again.');
   enter.hidden=current.trusted;
   expired=!current.trusted&&(!current.code||!freshSignIn(current));
   reveal.textContent=expired?'Get a new code':'Show my code';
   if(!current.trusted || rows.some(d=>!d.current&&freshSignIn(d)) || (lastDevices && rows.some(d=>!d.current&&!lastDevices.split(',').includes(d.id)))){
     alert.hidden=false;
     const fresh=!current.trusted&&Date.now()-Date.parse(current.created)<600000&&!!current.code;
     reveal.hidden=current.trusted;
     if(fresh&&offered!==current.id)showCode(current);
     if(!fresh)hideCode();
     alert.textContent=current.trusted?'New sign-in. Review your devices below.':
       fresh?'Confirm this sign-in on another device, or enter its code here.':'Code expired. Get a new one or enter the other code.';
     if(!shell.open)setTrigger('Review sign-in');
   }else{alert.hidden=reveal.hidden=true;setTrigger(me.profile?.name||me.username)}
   if(current.trusted&&offered===current.id){
     hideCode();reveal.hidden=true;offered='';say('This device is confirmed.');
   }
   if(shell.open&&me.role==='member'&&current.trusted)await remote.update(current,rows);
   else remote.reset();
   const pending=rows.filter(d=>current.trusted&&!d.current&&freshSignIn(d));
   if(review.open&&(reviewing==='pair'?current.trusted:!pending.some(d=>d.id===reviewing)))dismissReview();
   const next=pending.reverse().find(d=>d.active&&!seenSignins.has(d.id));
   if(next&&!document.hidden&&!document.querySelector('dialog[open]:not(#cloud-shell),.modal-backdrop:not(.hidden)'))reviewSignIn(next);
   lastDevices=ids;
   const list=el('session-list');list.replaceChildren();
   for(const d of rows){
     const row=document.createElement('div');row.className='session-row';
     const text=document.createElement('div'),info=document.createElement('small');
     text.textContent=d.label+(d.current?' · This device':'');
     info.textContent=(d.trusted?'Confirmed':'Unconfirmed')+' · '+(d.active?'Active':'Idle')+' · '+new Date(d.created).toLocaleString();
     text.append(info);row.append(text);
     if(!d.current){
       if(current.trusted&&freshSignIn(d))row.append(button('Confirm',()=>reviewSignIn(d)));
       row.append(button('Revoke',async()=>{
         if(!await confirm('Sign out '+d.label+'? This does not remove files or local pairings.'))return say('');
         await request('remove-device','POST',{id:d.id});await devices();say('Session revoked.');
       }));
     }
     list.append(row);
   }
 }
 el('refresh-devices').onclick=()=>run(async()=>{await devices();say('Device list refreshed.')});
 async function read(){
   const copy=await request('data');revision=copy.revision;
   if(!copy.data){cloudProduct.clear();return say('Nothing saved yet.')}
   say(await cloudProduct.apply(copy.data));
 }
 async function load(){
   googleEnabled=!!(await request('google-config'))?.enabled;googleControls();
   const user=await request('session');
   if(!user){clear();tab(false);return}
   if(user.username!==me?.username){clear();tab(false)}
   me=user;googleControls();revision=user.revision;login.hidden=true;el('cloud-signed').hidden=false;
   drawProfile();say('');
   el('cloud-data').hidden=me.role==='admin';
   panel.querySelectorAll('[data-write]').forEach(b=>b.hidden=me.role!=='member');
   if(ink){
     el('sync-start').closest('section').hidden=me.role!=='member';
     if(!initial||me.syncVersion)showSyncIntro(!me.syncVersion);
   }
   if(me.role==='admin')say('Registered accounts: '+(await request('stats')).accounts);
   else if(!ink&&!initial){await read();say('')}
   initial=true;await devices();
   clearInterval(timer);timer=setInterval(()=>{
     if(shell.open&&!document.hidden&&!codeBox.open&&!review.open)run(devices,true);
   },8000);
 }
 function tab(create){
   el('signin-tab').setAttribute('aria-pressed',!create);
   el('signup-tab')?.setAttribute('aria-pressed',create);
   el('repeat-label').hidden=!create;el('repeat-key').required=create;
   login.elements.password.autocomplete=create?'new-password':'current-password';
   el('cloud-submit').value=create?'register':'login';
   el('cloud-submit').textContent=create?'Create account →':'Sign in →';
   say('');
 }
 el('signin-tab').onclick=()=>tab(false);
 if(el('signup-tab'))el('signup-tab').onclick=()=>tab(true);
 login.onsubmit=e=>{
   e.preventDefault();
   const data=Object.fromEntries(new FormData(login)),route=el('cloud-submit').value;
   if(route==='register'&&data.password!==el('repeat-key').value)return say('Passwords do not match.');
   login.elements.password.value=el('repeat-key').value='';
   run(async()=>{await request(route,'POST',data);await load()});
 };
 for(const [id,route] of [['cloud-out','logout'],['cloud-all','revoke'],['cloud-erase','erase'],['cloud-password','password']]){
   el(id).onclick=()=>run(async()=>{
     if(me?.googleOnly&&(route==='erase'||route==='password'))return googleFlow(route);
     const data={};
     if(['password','erase'].includes(route)){
       data.password=el('erase-key').value;
       if(route==='password')data.replacement=el('change-key').value;
       el('erase-key').value=el('change-key').value='';
       if(!data.password)return say('Enter the current password.');
     }
     if(route==='erase'&&!await confirm('Permanently delete this account and all its saved copies?'))return say('');
     sync?.pause();
     await request(route,'POST',data);clear();tab(false);
     say(route==='erase'?'Account deleted. Local data stays here.':route==='password'?'Password updated. Sign in again.':'Signed out. Local data stays here.');
   });
 }
 if(!ink||!native){
   el('cloud-clear').onclick=()=>run(async()=>{
     if(!await confirm('Delete the saved copy? Local data is unchanged.'))return say('');
     revision=(await request('data','DELETE',{revision})).revision;cloudProduct.clear();say('Saved copy deleted.');
   });
   el(cloudProduct.save).onclick=()=>run(async()=>{
     if(!await confirm('Save to '+me.username+' and replace any previous copy?'))return say('');
     const data=await cloudProduct.collect();
     revision=(await request('data','PUT',{revision,data})).revision;
     say('Saved to your account.');
   });
   el(cloudProduct.load).onclick=()=>run(read);
 }
 shell.onclose=()=>{
   remote.reset();clearInterval(timer);
   dismissReview();hideCode();
   cancelGoogle?.();
   for(const id of ['repeat-key','erase-key','change-key','remote-key','remote-confirm','sync-key'])if(el(id))el(id).value='';
   login.elements.password.value='';
   if(native)AccountHost.close();
 };
 el('cloud-close').onclick=()=>shell.close();
 clear();
 trigger.onclick=()=>{show();run(load)};
 if(native)trigger.click();
 // Local sharing has no dependency on an available account service.
 window.openAccount=trigger.onclick;
 window.addEventListener('pagehide',clear);
})();
