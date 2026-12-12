const menu = document.querySelector('#menu');
const nav = document.querySelector('#nav');
function setMenu(open) {
  nav.classList.toggle('open', open);
  menu.setAttribute('aria-expanded', String(open));
}
menu.onclick = () => setMenu(!nav.classList.contains('open'));
nav.onclick = () => setMenu(false);
document.addEventListener('keydown', event => {
  if (event.key === 'Escape' && nav.classList.contains('open')) {
    setMenu(false);
    menu.focus();
  }
});
document.addEventListener('click', event => {
  if (!menu.contains(event.target) && !nav.contains(event.target)) setMenu(false);
});

const choices = document.querySelectorAll('.switch button');
for (const choice of choices) {
  choice.onclick = () => {
    for (const other of choices) other.setAttribute('aria-pressed', String(choice === other));
    for (const image of document.querySelectorAll('[data-model]')) {
      image.src = image.dataset.model + '-' + choice.dataset.theme + '.png';
      image.parentElement.href = image.src;
    }
  };
}

const art = document.querySelector('.art');
const screens = document.querySelector('.screens');
const reduce = matchMedia('(prefers-reduced-motion: reduce)');
const clamp = value => Math.max(0, Math.min(1, value));
let pending = false;
function draw() {
  pending = false;
  if (reduce.matches) return;
  const rect = art.getBoundingClientRect();
  const travel = clamp((Math.min(180, innerHeight * .25) - rect.top) / (rect.height * .72));
  art.style.setProperty('--x', travel * 118 + '%');
  art.style.setProperty('--y', (travel * 32 - 28 * Math.sin(travel * Math.PI)) + '%');
  art.style.setProperty('--spin', travel * 28 + 'deg');
  art.style.setProperty('--turn', travel * -12 + 'deg');
  const tilt = clamp((screens.getBoundingClientRect().top / innerHeight - .22) * 1.6);
  screens.style.setProperty('--tilt', tilt * 14 + 'deg');
}
function schedule() {
  if (!pending) {
    pending = true;
    requestAnimationFrame(draw);
  }
}
addEventListener('scroll', schedule, {passive:true});
addEventListener('resize', schedule);
reduce.addEventListener('change', schedule);
draw();

// A source checkout has no binaries. Only offer local files when packaged.
async function enableDownloads() {
  const links = document.querySelectorAll('[data-file]');
  if (location.protocol !== 'file:') {
    const response = await fetch('downloads/SHA256SUMS');
    if (!response.ok) return;
    const sums = await response.text();
    if (![...links].every(link => sums.includes('  ' + link.dataset.file))) return;
  }
  for (const link of links) {
    link.href = 'downloads/' + link.dataset.file;
    link.download = link.dataset.file;
    link.querySelector('span').textContent = link.dataset.file.endsWith('.zip') ? 'Download ZIP' : 'Download APK';
  }
  document.querySelector('#sums').hidden = false;
  document.querySelector('#source-build').hidden = true;
}
enableDownloads().catch(() => { /* Keep the GitHub links when offline. */ });
