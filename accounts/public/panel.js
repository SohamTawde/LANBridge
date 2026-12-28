'use strict';
(() => {
 const entry=document.currentScript;
 const name=entry.dataset.product;
 const ink=name==='Scribbly';
 const native=!!window.AccountHost;
 const initial=entry.dataset.register!=='closed';
 const host=document.createElement('div');
 host.id='account-root';
 const logo=ink?'<svg viewBox="0 0 40 40"><rect x="5" y="7" width="30" height="29" rx="8" fill="#ffd849"/><path d="M12 4v7m8-7v7m8-7v7M12 24q3-9 7 0m2 0q3-9 7 0"/></svg>':'<svg viewBox="0 0 40 40"><path d="M22 13l3-3a7 7 0 0 1 10 10l-6 6a7 7 0 0 1-10 0M18 27l-3 3A7 7 0 0 1 5 20l6-6a7 7 0 0 1 10 0M15 21h10"/></svg>';
 const scribControls=`<section class="cloud-card">
 <div id="sync-intro" hidden>
 <h3>Ready to write</h3>
 <p>Your notes stay on this device. To see them on another device, set up encrypted sync. You can do that anytime in Account &amp; sync.</p>
 <div class="setup-actions"><button class="cloud-primary" id="back-to-notes">Back to notes</button>
 <button id="setup-sync" aria-controls="sync-settings" aria-expanded="false">Set up sync</button></div>
 </div>
 <div id="sync-settings">
 <h3>Encrypted sync</h3>
 <p>Choose a private phrase of at least 12 characters. Use the same phrase on your other devices. Keep it safe and separate from your password.</p>
 <details><summary>What gets synced?</summary>
 <p>${native?'Keep this panel open to sync plain text. Vault and attachments stay on this phone. Moving a previously synced note to the vault leaves its earlier copy online.':'While unlocked, this workspace syncs local notes, attachments and trash. The encrypted copy has a 5 MiB limit.'}</p></details>
 <label id="sync-label">Sync phrase<input id="sync-key" type="password" autocomplete="off" placeholder="12+ characters"></label>
 <button id="sync-start" class="cloud-primary">Unlock sync</button><button hidden id="sync-now">Sync now</button>
 <button hidden id="sync-stop">Pause</button>
 <output id="sync-info" role="status">Off · local only</output>
 <details><summary>Manage sync storage</summary><button id="sync-delete" class="danger">Delete remote sync copy</button></details>
 </div></section>
 ${native?'':`<details class="cloud-card"><summary>Manual backup</summary><p>A separate encrypted copy up to 10 MiB, including trash. Restoring adds missing notes to this browser or PC. Local notes stay after sign-out.</p><label>Backup password<input id="remote-key" type="password" autocomplete="off"></label><label>Repeat to upload<input id="remote-confirm" type="password" autocomplete="off"></label><button data-write id="save-cloud">Back up now</button><button id="restore-cloud">Restore missing notes</button><button data-write id="cloud-clear">Delete backup</button></details>`}`;
 const lanControls=`<details class="cloud-card"><summary>Device nicknames</summary><p>Private list only. Scan a QR code in Bridge to pair and transfer files.</p><label>One per line<textarea id="device-labels" rows="3" placeholder="Home laptop&#10;Work phone"></textarea></label>
 <button data-write id="save-labels">Save list</button><button id="load-labels">Reload list</button><button data-write id="cloud-clear">Delete list</button></details>`;
 // The template contains only bundled strings. Render user-controlled values with textContent.
 host.innerHTML=`<dialog id="cloud-shell" aria-label="Remote Bridge" class="${ink?'ink':'prism'}">
 <header class="cloud-top"><span class="cloud-mark">${logo}</span><strong>Remote Bridge</strong><button id="cloud-close" aria-label="Close account">×</button></header>
 <div id="google-wait" hidden role="status"><span>Complete sign-in with Google…</span><button id="google-cancel" type="button">Cancel</button></div>
 <section id="cloud" data-app="${ink?'SCRIBBLY':'LANBRIDGE'}">
 <form id="cloud-login" method="post" action="/api/login">
 <div class="cloud-hero"><h2 id="account-title">${ink?'Welcome back':'Send text anywhere'}</h2>
 <p>${ink?'Keep your notes together, even when you switch screens.':'Sign in on both devices to send clipboard text across networks. Local sharing works without an account.'}</p></div>
 <button id="google-login" type="button" hidden>
 <svg viewBox="0 0 18 18" aria-hidden="true"><path fill="#4285F4" d="M17.64 9.2c0-.64-.06-1.25-.16-1.84H9v3.49h4.84a4.14 4.14 0 0 1-1.8 2.72v2.26h2.91c1.7-1.57 2.69-3.88 2.69-6.63z"/><path fill="#34A853" d="M9 18c2.43 0 4.47-.81 5.96-2.18l-2.91-2.26c-.81.54-1.84.86-3.05.86-2.34 0-4.33-1.58-5.04-3.71H.95v2.33A9 9 0 0 0 9 18z"/><path fill="#FBBC05" d="M3.96 10.71a5.41 5.41 0 0 1 0-3.42V4.96H.95a9 9 0 0 0 0 8.08z"/><path fill="#EA4335" d="M9 3.58c1.32 0 2.51.45 3.45 1.35l2.59-2.59A8.7 8.7 0 0 0 9 0 9 9 0 0 0 .95 4.96l3.01 2.33C4.67 5.16 6.66 3.58 9 3.58z"/></svg>
 Continue with Google</button>
 <div class="cloud-tabs"><button type="button" id="signin-tab" aria-pressed="true">Sign in</button>${initial?'<button type="button" id="signup-tab" aria-pressed="false">Create account</button>':''}</div>
 <label>Username<input name="username" required minlength="3" maxlength="32" pattern="[A-Za-z0-9][A-Za-z0-9_\\-]{2,31}" autocomplete="username" placeholder="Your username"></label>
 <label>Password<input name="password" required type="password" minlength="15" maxlength="256" autocomplete="current-password" placeholder="At least 15 characters"></label>
 <label id="repeat-label" hidden>Repeat password<input id="repeat-key" type="password" autocomplete="new-password"></label>
 <label>Name this device<input name="device" required maxlength="48" autocomplete="off"></label>
 <button id="cloud-submit" class="cloud-primary" value="login">Sign in →</button>
 <p>Optional. You can keep using ${name} offline.</p></form>
 <div id="cloud-signed" hidden>
 <section class="profile-head"><span id="user-avatar"></span><div><strong id="cloud-user"></strong><small id="cloud-handle"></small></div><button id="profile-toggle">Edit</button></section>
 <section id="edit-profile" hidden class="cloud-card"><label>Display name<input maxlength="48" id="profile-name"></label>
 <div class="swatches" id="avatars"></div><button id="profile-save" class="cloud-primary">Save profile</button></section>
 <p id="session-alert" role="status" hidden></p>
 <button id="enter-signin-code" class="cloud-primary" hidden>Enter the other code</button>
 <button id="show-signin-code" hidden>Show my code</button>
 <section id="remote-bridge" hidden aria-label="Remote clipboard">
  <div class="rb-head"><h2>Clipboard</h2><span class="rb-badge"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="10" width="14" height="11" rx="3"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></svg>Encrypted</span></div>
  <div id="rb-incoming" hidden>
   <div class="rb-head"><strong id="rb-sender"></strong><span id="rb-time"></span></div>
   <pre id="rb-preview" dir="auto"></pre>
   <div class="rb-actions"><button id="rb-dismiss">Dismiss</button><button id="rb-copy" class="cloud-primary">Copy text</button></div>
  </div>
  <div class="rb-compose">
   <div class="rb-destination"><label for="rb-target">To</label><select id="rb-target" aria-describedby="rb-hint"></select>
   <button aria-label="Refresh devices" title="Refresh devices" id="rb-refresh"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11a8 8 0 1 0-2 6M20 4v7h-7"/></svg></button></div>
   <p id="rb-hint"></p>
   <textarea id="rb-text" aria-label="Text to send" placeholder="Paste or type text to send…" rows="4" dir="auto" spellcheck="false" autocomplete="off"></textarea>
   <div class="rb-actions"><button id="rb-paste">Paste</button><output id="rb-size" for="rb-text"></output><button class="cloud-primary" id="rb-send" disabled>Send text <svg viewBox="0 0 24 24" aria-hidden="true"><path d="m21 3-8 18-2-8-8-2zM11 13 21 3"/></svg></button></div>
  </div>
  <p id="rb-status" role="status"></p>
  <p class="rb-help">Only text you send leaves this device. A new clip replaces the previous one and expires in 10 minutes.</p>
 </section>
 <div id="cloud-data">${ink?scribControls:lanControls}</div>
 <section class="cloud-card"><h3>Signed-in devices</h3>
 <p>${ink?'Only confirm a code you see on your own device.':'Confirm devices you recognise. Nearby sharing still uses local pairing.'}</p>
 <div id="session-list"></div><button id="refresh-devices">Refresh</button></section>
 <details class="cloud-card"><summary>Security & privacy</summary>
 <p id="google-description" hidden></p>
 <button id="cloud-all">Sign out everywhere</button>
 <label>Current password<input type="password" id="erase-key" autocomplete="off"></label>
 <button id="google-link" hidden>Link Google account</button>
 <button id="google-unlink" hidden>Disconnect Google</button>
 <label>New password<input type="password" id="change-key" placeholder="Only for password changes" autocomplete="new-password"></label>
 <button id="cloud-password">Change password</button><button class="danger" id="cloud-erase">Delete account</button></details>
 <button id="cloud-out">Sign out</button></div>
 <p id="cloud-status" role="status"></p></section></dialog>
 <dialog id="google-enroll" class="${ink?'ink':'prism'}" aria-labelledby="setup-title" aria-describedby="setup-intro"><form method="dialog">
 <div class="setup-brand"><span class="cloud-mark" aria-hidden="true">${logo}</span>${name}
 <button type="button" id="setup-cancel" aria-label="Cancel setup">×</button></div>
 <h2 id="setup-title">Welcome to ${name}!</h2>
 <p id="setup-intro">Choose a username to finish setting up your account. Next time, just sign in with Google.</p>
 <label for="google-username">Username</label>
 <input id="google-username" required minlength="3" maxlength="32" pattern="[A-Za-z0-9][A-Za-z0-9_\\-]{2,31}" autocomplete="off" autocapitalize="none" spellcheck="false" placeholder="Your username" aria-describedby="setup-help" autofocus>
 <small id="setup-help">3–32 characters. Start with a letter or number.</small>
 <button class="cloud-primary" value="create">Create ${name} account</button>
 <p class="setup-note">${ink?'Sync is optional. You can set it up later.':'You can pair devices separately when you’re ready to share.'}</p>
 <button class="setup-existing" value="existing" formnovalidate>I already have a ${name} account</button></form></dialog>
 <dialog id="review-signin" class="${ink?'ink':'prism'}" aria-labelledby="review-title">
 <form>
 <div class="review-icon" aria-hidden="true"><svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round"><rect x="5" y="2" width="14" height="20" rx="3"/><path d="M8.5 11l2.5 2.5 4.5-5M11 18h2"/></svg></div>
 <h2 id="review-title">Confirm a new sign-in</h2>
 <p id="review-instructions">Did you just sign in on <strong id="review-device"></strong>? Enter the six digits shown there. Only confirm a device you recognise.</p>
 <p id="pair-instructions" hidden></p>
 <label for="review-code">Code from your other device</label>
 <input id="review-code" aria-describedby="review-message" autocomplete="off" type="text" inputmode="numeric" maxlength="6" pattern="[0-9]{6}" required placeholder="000000" dir="ltr">
 <label id="review-password-label" hidden>Account password<input id="review-password" type="password" autocomplete="current-password"></label>
 <p id="review-message" role="alert"></p>
 <div class="review-actions"><button type="button" id="review-later">Not now</button><button id="review-submit" class="cloud-primary" type="submit">Confirm</button></div>
 </form></dialog>
 <dialog id="signin-code" class="${ink?'ink':'prism'}" aria-labelledby="signin-code-title" aria-describedby="signin-code-help">
 <form method="dialog">
 <div class="code-symbol" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.9"><path d="M12 2 21 6V12Q20 18 12 22Q4 18 3 12V6Z"/><path d="m8 12 3 3 5-6"/></svg></div>
 <h2 id="signin-code-title">Confirm this device</h2>
 <p id="signin-code-help">On a confirmed device, open your account and choose <strong>Confirm</strong> beside this device.</p>
 <div id="signin-digits" dir="ltr" role="group" aria-label="Sign-in code"></div>
 <p class="code-note">Only use this code on your own device. It expires in 10 minutes.</p>
 <div class="pair-choice"><strong>Both devices showing a code?</strong><p>Keep the other screen open and enter its code here.</p></div>
 <button type="button" class="cloud-primary" id="enter-other-code">Enter the other code</button>
 <button id="close-signin-code">Done</button>
 </form></dialog>
 <dialog id="cloud-confirm"><form method="dialog"><p></p><input hidden id="verification-code" autocomplete="off" inputmode="numeric" maxlength="6" placeholder="6-digit code"><button value="no">Cancel</button><button value="yes" class="cloud-primary">Continue</button></form></dialog>`;
 document.body.append(host);
 const shell=document.getElementById('cloud-shell');
 const trigger=document.createElement('button');
 trigger.type='button';
 trigger.id='open-cloud';
 trigger.setAttribute('aria-haspopup','dialog');
 trigger.setAttribute('aria-controls','cloud-shell');
 const label=document.createElement('span');
 if(!ink){
   trigger.innerHTML='<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18a5 5 0 0 1-.6-9.96A7 7 0 0 1 18.8 10 4.1 4.1 0 0 1 19 18h-2M9 15l3-3 3 3m-3-3v9"/></svg>';
 }
 trigger.append(label);
 function setTrigger(text){
   label.textContent='Remote Bridge';
   trigger.title=text?'Remote Bridge · '+text:'Send text across networks';
   trigger.classList.toggle('has-account',!!text);
 }
 setTrigger();
 if(!native){
   if(ink)document.querySelector('.sidebar-base')?.prepend(trigger);
   else {
     const bar=document.querySelector('.topbar-right');
     if(bar)bar.prepend(trigger);
     else document.querySelector('header.wrap .small')?.before(trigger);
   }
   if(ink){
     const other=trigger.cloneNode(true);
     other.id='prefs-account';
     other.onclick=()=>trigger.click();
     document.getElementById('prefs').querySelector('.modal-top').after(other);
   }
 }
 window.accountPanel={name,native,ink,trigger,shell,setTrigger,
   show(){
     shell.classList.toggle('night',document.documentElement.classList.contains('dark')||document.documentElement.dataset.theme==='dark'||(native&&AccountHost.dark()));
     if(!shell.open) shell.showModal();
   },
   confirm(text,code=false){
     const dialog=document.getElementById('cloud-confirm');
     const input=document.getElementById('verification-code');
     input.hidden=!code;input.value='';
     dialog.querySelector('p').textContent=text;
     dialog.returnValue='';dialog.showModal();
     return new Promise(resolve=>{dialog.onclose=()=>{const result=dialog.returnValue==='yes'?(code?input.value:true):false;input.value='';resolve(result)};});
   }
 };
})();
