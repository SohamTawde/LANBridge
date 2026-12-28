'use strict';
const cloudProduct = (() => {
  const labels = document.getElementById('device-labels');
  return {
    save:'save-labels', load:'load-labels', autoLoad:true,
    clear() { labels.value = ''; },
    apply(data) { labels.value = data.join('\n'); return 'List loaded.'; },
    collect() {
      const items = labels.value.split('\n').map(s=>s.trim()).filter(Boolean);
      if (!items.length || items.length > 12) throw Error('Enter 1–12 unique names, one per line.');
      return items;
    }
  };
})();
