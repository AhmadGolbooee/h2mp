/* Cloud Panah client-side application (no backend/API; browser-local storage). */
(() => {
  'use strict';

  const LS_USERS = 'cloudpanah_users_v1';
  const LS_SESSION = 'cloudpanah_session_v1';
  const DB_NAME = 'cloudpanah_files';
  const DB_VERSION = 1;
  const PLAN_DEFS = [
    {
      id: 'base', name: 'پایه', label: 'پلن پایه', quotaGB: 100, monthly: 0, yearly: 0,
      desc: 'مناسب استفاده شخصی و نگهداری فایل‌های روزمره', cta: 'شروع رایگان',
      features: [
        { text: '۱۰۰ گیگابایت فضای ذخیره‌سازی', on: true },
        { text: 'آپلود و دانلود نامحدود', on: true },
        { text: 'ساخت لینک اشتراک', on: true },
        { text: 'پشتیبان‌گیری خودکار', on: false },
        { text: 'بازیابی نسخه‌های قبلی فایل', on: false },
        { text: 'پشتیبانی اولویت‌دار', on: false }
      ]
    },
    {
      id: 'pro', name: 'حرفه‌ای', label: 'پلن حرفه‌ای', quotaGB: 500, monthly: 99000, yearly: 990000,
      desc: 'مناسب کاربران پرمصرف و تیم‌های کوچک', cta: 'انتخاب پلن حرفه‌ای',
      features: [
        { text: '۵۰۰ گیگابایت فضای ذخیره‌سازی', on: true },
        { text: 'آپلود و دانلود نامحدود', on: true },
        { text: 'ساخت لینک اشتراک', on: true },
        { text: 'پشتیبان‌گیری خودکار', on: true },
        { text: 'بازیابی نسخه‌های قبلی فایل', on: true },
        { text: 'پشتیبانی اولویت‌دار', on: false }
      ]
    },
    {
      id: 'org', name: 'سازمانی', label: 'پلن سازمانی', quotaGB: 2048, monthly: 299000, yearly: 2990000,
      desc: 'مناسب کسب‌وکارها و حجم داده بالا', cta: 'انتخاب پلن سازمانی',
      features: [
        { text: '۲ ترابایت فضای ذخیره‌سازی', on: true },
        { text: 'آپلود و دانلود نامحدود', on: true },
        { text: 'ساخت لینک اشتراک', on: true },
        { text: 'پشتیبان‌گیری خودکار', on: true },
        { text: 'بازیابی نسخه‌های قبلی فایل', on: true },
        { text: 'پشتیبانی اولویت‌دار', on: true },
        { text: 'مدیریت متمرکز فایل‌ها', on: true }
      ]
    }
  ];
  const PLANS = Object.fromEntries(PLAN_DEFS.map((plan) => [plan.id, plan]));
  const CATEGORY_META = {
    document: { label: 'اسناد', icon: '📄' },
    image: { label: 'تصاویر', icon: '🖼️' },
    video: { label: 'ویدیوها', icon: '🎬' },
    archive: { label: 'آرشیوها', icon: '🗜️' },
    other: { label: 'سایر', icon: '📦' }
  };
  const EXT_CATEGORY = {
    pdf: 'document', doc: 'document', docx: 'document', txt: 'document', rtf: 'document', xls: 'document', xlsx: 'document', csv: 'document', ppt: 'document', pptx: 'document', odt: 'document',
    jpg: 'image', jpeg: 'image', png: 'image', gif: 'image', webp: 'image', svg: 'image', bmp: 'image', heic: 'image',
    mp4: 'video', mkv: 'video', mov: 'video', webm: 'video', avi: 'video', m4v: 'video',
    zip: 'archive', rar: 'archive', '7z': 'archive', tar: 'archive', gz: 'archive', bz2: 'archive', xz: 'archive'
  };

  const $ = (sel) => document.querySelector(sel);
  const $$ = (sel) => Array.from(document.querySelectorAll(sel));
  let currentUser = null;
  let files = [];
  let folders = [];
  let links = [];
  let activeFilter = 'all';
  let searchTerm = '';
  let toastTimer = null;
  let dialogResolver = null;
  let billingCycle = 'monthly';
  let previewUrl = null;
  let userSettings = { notifications: true, autoSync: false, preview: true, compact: false };
  const FOOTER_INFO = {
    privacy: {
      title: 'حریم خصوصی',
      message: 'اطلاعات حساب و فایل‌های شما به‌صورت محرمانه نگهداری می‌شود و بدون اجازه شما در اختیار شخص یا سرویس دیگری قرار نمی‌گیرد.'
    },
    terms: {
      title: 'شرایط استفاده',
      message: 'استفاده از فضای ابری کلود پناه به معنای پذیرش نگهداری مسئولانه از حساب کاربری و محتوای آپلودشده است. مسئولیت حفظ رمز عبور حساب بر عهده کاربر است.'
    },
    support: {
      title: 'پشتیبانی',
      message: 'برای ارتباط با تیم پشتیبانی می‌توانید از طریق ایمیل support@cloud-panah.ir پیام ارسال کنید. پاسخ‌گویی در روزهای کاری انجام می‌شود.'
    }
  };

  function showToast(message) {
    const toast = $('#toast');
    toast.textContent = message;
    toast.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toast.classList.remove('show'), 2600);
  }

  function loadJSON(key, fallback) {
    try {
      const raw = localStorage.getItem(key);
      return raw ? JSON.parse(raw) : fallback;
    } catch {
      return fallback;
    }
  }

  function saveJSON(key, value) {
    try { localStorage.setItem(key, JSON.stringify(value)); } catch { showToast('ذخیره‌سازی مرورگر در دسترس نیست.'); }
  }

  function randomHex(bytes = 16) {
    const arr = new Uint8Array(bytes);
    if (window.crypto && crypto.getRandomValues) crypto.getRandomValues(arr);
    else for (let i = 0; i < arr.length; i++) arr[i] = Math.floor(Math.random() * 256);
    return Array.from(arr).map((b) => b.toString(16).padStart(2, '0')).join('');
  }

  function newId() {
    return randomHex(8) + '-' + Date.now().toString(36);
  }

  async function hashPassword(password, salt) {
    const data = `${salt}:${password}`;
    if (window.crypto && crypto.subtle) {
      const buf = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(data));
      return Array.from(new Uint8Array(buf)).map((b) => b.toString(16).padStart(2, '0')).join('');
    }
    let h1 = 0x811c9dc5;
    for (let i = 0; i < data.length; i++) { h1 ^= data.charCodeAt(i); h1 = Math.imul(h1, 0x01000193); }
    return (h1 >>> 0).toString(16).padStart(8, '0') + data.length.toString(16);
  }

  function getUsers() { return loadJSON(LS_USERS, []); }
  function saveUsers(users) { saveJSON(LS_USERS, users); }
  function getSession() { return loadJSON(LS_SESSION, null); }
  function setSession(userId) { saveJSON(LS_SESSION, { userId, createdAt: Date.now() }); }
  function clearSession() { try { localStorage.removeItem(LS_SESSION); } catch { /* ignore */ } }

  /* ---------- IndexedDB file storage ---------- */
  let dbPromise = null;
  function openDB() {
    if (!('indexedDB' in window)) return Promise.reject(new Error('مرورگر شما از ذخیره‌سازی فایل پشتیبانی نمی‌کند.'));
    if (dbPromise) return dbPromise;
    dbPromise = new Promise((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, DB_VERSION);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains('files')) {
          const store = db.createObjectStore('files', { keyPath: 'id' });
          store.createIndex('userId', 'userId', { unique: false });
        }
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => { dbPromise = null; reject(req.error); };
    });
    return dbPromise;
  }
  function txDone(tx) {
    return new Promise((resolve, reject) => {
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error || new Error('ذخیره‌سازی انجام نشد.'));
    });
  }
  async function addFileRecord(record) {
    const db = await openDB();
    const tx = db.transaction('files', 'readwrite');
    tx.objectStore('files').put(record);
    await txDone(tx);
  }
  async function getFilesForUser(userId) {
    const db = await openDB();
    return new Promise((resolve, reject) => {
      const tx = db.transaction('files', 'readonly');
      const req = tx.objectStore('files').index('userId').getAll(userId);
      req.onsuccess = () => resolve(req.result || []);
      req.onerror = () => reject(req.error);
    });
  }
  async function getFileRecord(id) {
    const db = await openDB();
    return new Promise((resolve, reject) => {
      const tx = db.transaction('files', 'readonly');
      const req = tx.objectStore('files').get(id);
      req.onsuccess = () => resolve(req.result || null);
      req.onerror = () => reject(req.error);
    });
  }
  async function deleteFileRecord(id) {
    const db = await openDB();
    const tx = db.transaction('files', 'readwrite');
    tx.objectStore('files').delete(id);
    await txDone(tx);
  }

  /* ---------- helpers ---------- */
  function userKey(prefix) { return `${prefix}_${currentUser.id}`; }
  function loadUserCollections() {
    folders = loadJSON(userKey('cloudpanah_folders'), []);
    links = loadJSON(userKey('cloudpanah_links'), []);
  }
  function saveFolders() { saveJSON(userKey('cloudpanah_folders'), folders); }
  function saveLinks() { saveJSON(userKey('cloudpanah_links'), links); }

  function formatBytes(bytes) {
    if (!bytes || bytes <= 0) return '۰ بایت';
    const units = ['بایت', 'کیلوبایت', 'مگابایت', 'گیگابایت', 'ترابایت'];
    let value = bytes;
    let i = 0;
    while (value >= 1024 && i < units.length - 1) { value /= 1024; i++; }
    const num = value >= 10 || i === 0 ? Math.round(value) : Math.round(value * 10) / 10;
    return `${num.toLocaleString('fa-IR')} ${units[i]}`;
  }
  function formatDate(ts) {
    try { return new Date(ts).toLocaleDateString('fa-IR'); } catch { return ''; }
  }
  function categoryForFile(file) {
    const ext = (file.name.split('.').pop() || '').toLowerCase();
    if (EXT_CATEGORY[ext]) return EXT_CATEGORY[ext];
    if ((file.type || '').startsWith('image/')) return 'image';
    if ((file.type || '').startsWith('video/')) return 'video';
    if ((file.type || '').startsWith('audio/')) return 'other';
    if ((file.type || '').includes('pdf') || (file.type || '').startsWith('text/')) return 'document';
    return 'other';
  }
  function planForUser(user) { return PLANS[user.plan] || PLANS.base; }
  function storageUsed() { return files.reduce((sum, f) => sum + (Number(f.size) || 0), 0); }
  function quotaBytes() { return planForUser(currentUser).quotaGB * 1024 * 1024 * 1024; }

  /* ---------- rendering ---------- */
  function updateUserChrome() {
    const name = (currentUser.name || currentUser.email || '').trim();
    $('#userAvatar').textContent = name ? name.charAt(0).toUpperCase() : '؟';
    $('#userNameTop').textContent = name;
    $('#welcomeLine').textContent = `سلام ${name}؛ خلاصه‌ای از وضعیت فضای ذخیره‌سازی شما`;
    const plan = planForUser(currentUser);
    $('#planLabel').textContent = plan.label;
    $('#statPlan').textContent = plan.label;
  }

  function renderStorage() {
    const used = storageUsed();
    const quota = quotaBytes();
    const percent = quota > 0 ? Math.min(100, (used / quota) * 100) : 0;
    const percentLabel = `${Math.round(percent).toLocaleString('fa-IR')}٪`;
    $('#storagePercent').textContent = percentLabel;
    $('#storageMeter').style.width = `${percent}%`;
    $('#storageText').textContent = `${formatBytes(used)} از ${formatBytes(quota)}`;
    $('#statUsed').textContent = formatBytes(used);
    $('#statFiles').textContent = files.length.toLocaleString('fa-IR');
    $('#statFilesSize').textContent = files.length ? formatBytes(used) : 'بدون فایل';
    $('#statFolders').textContent = folders.length.toLocaleString('fa-IR');
    $('#statLinks').textContent = links.length.toLocaleString('fa-IR');

    const donut = $('#storageDonut');
    donut.style.background = `conic-gradient(var(--blue-600) 0 ${percent}%, #e8eef7 ${percent}% 100%)`;
    $('#donutText').innerHTML = `${percentLabel}<small>مصرف</small>`;
    $('#remainingText').textContent = used > 0
      ? `${formatBytes(Math.max(0, quota - used))} فضای خالی برای ذخیره‌سازی دارید.`
      : 'هنوز فایلی آپلود نشده است.';

    const breakdown = $('#usageBreakdown');
    const totals = {};
    Object.keys(CATEGORY_META).forEach((key) => { totals[key] = 0; });
    files.forEach((file) => { totals[file.category] = (totals[file.category] || 0) + (Number(file.size) || 0); });
    const active = Object.keys(CATEGORY_META).filter((key) => totals[key] > 0);
    if (!active.length) {
      breakdown.innerHTML = '<span class="muted small">پس از آپلود فایل‌ها، توزیع دسته‌ها اینجا نمایش داده می‌شود.</span>';
    } else {
      const percentages = {};
      breakdown.innerHTML = active.map((key) => {
        const pct = used > 0 ? Math.round((totals[key] / used) * 100) : 0;
        percentages[key] = pct;
        return `<div class="usage-row" data-category="${key}"><span>${CATEGORY_META[key].label}</span><div class="meter"><span></span></div><b>${pct.toLocaleString('fa-IR')}٪</b></div>`;
      }).join('');
      breakdown.querySelectorAll('.usage-row').forEach((row) => {
        const bar = row.querySelector('.meter > span');
        if (bar) bar.style.width = `${percentages[row.dataset.category] || 0}%`;
      });
    }
  }

  function recentFiles() {
    return [...files].sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0)).slice(0, 5);
  }

  function renderRecent() {
    const recent = recentFiles();
    const html = recent.length ? recent.map((file) => `
      <div class="list-row">
        <span class="list-main"><span class="file-icon">${CATEGORY_META[file.category].icon}</span><b>${escapeHtml(file.name)}</b></span>
        <span class="meta">${formatBytes(file.size)} · ${formatDate(file.createdAt)}</span>
      </div>
    `).join('') : '<div class="empty-state">هنوز فایلی آپلود نکرده‌اید.</div>';
    $('#dashRecent').innerHTML = html;
    $('#recentList').innerHTML = html;
  }

  function escapeHtml(value) {
    return String(value).replace(/[&<>"']/g, (ch) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[ch]));
  }

  function filteredFiles() {
    const term = searchTerm.trim().toLowerCase();
    return files
      .filter((file) => activeFilter === 'all' || file.category === activeFilter)
      .filter((file) => !term || file.name.toLowerCase().includes(term))
      .sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0));
  }

  function renderCategories() {
    const container = $('#categoryCards');
    if (!container) return;
    container.innerHTML = Object.entries(CATEGORY_META).map(([key, meta]) => {
      const items = files.filter((file) => file.category === key);
      const size = items.reduce((sum, file) => sum + (Number(file.size) || 0), 0);
      return `
        <button class="cat-card" type="button" data-category="${key}">
          <span class="cat-top"><span class="file-icon">${meta.icon}</span><span class="cat-badge">${items.length.toLocaleString('fa-IR')} فایل</span></span>
          <h3>${meta.label}</h3>
          <p>${items.length ? formatBytes(size) : 'هنوز فایلی در این دسته نیست'}</p>
        </button>
      `;
    }).join('');
  }

  function renderFolders() {
    const list = $('#folderList');
    if (!folders.length) {
      list.innerHTML = '<span class="muted small">پوشه‌ای ساخته نشده است.</span>';
      return;
    }
    list.innerHTML = folders.map((folder) => `
      <div class="folder-card">
        <span class="name"><span>📁</span><b title="${escapeHtml(folder.name)}">${escapeHtml(folder.name)}</b></span>
        <button class="mini-btn danger" type="button" data-folder-delete="${folder.id}">حذف</button>
      </div>
    `).join('');
  }

  function renderFiles() {
    renderFolders();
    const list = $('#fileList');
    const rows = filteredFiles();
    if (!rows.length) {
      list.innerHTML = `<div class="empty-state">${files.length ? 'فایلی با این جستجو یا فیلتر پیدا نشد.' : 'هنوز فایلی آپلود نکرده‌اید. از دکمه «آپلود فایل» استفاده کنید.'}</div>`;
      return;
    }
    list.innerHTML = rows.map((file) => `
      <div class="file-row">
        <span class="file-name"><span class="file-icon">${CATEGORY_META[file.category].icon}</span><b title="${escapeHtml(file.name)}">${escapeHtml(file.name)}</b></span>
        <span>${CATEGORY_META[file.category].label}</span>
        <span>${formatBytes(file.size)}</span>
        <span>${formatDate(file.createdAt)}</span>
        <span class="file-actions">
          <button class="mini-btn" type="button" data-preview="${file.id}">پیش‌نمایش</button>
          <button class="mini-btn" type="button" data-download="${file.id}">دانلود</button>
          <button class="mini-btn danger" type="button" data-delete="${file.id}">حذف</button>
        </span>
      </div>
    `).join('');
  }

  function renderShared() {
    const select = $('#shareFileSelect');
    if (!files.length) {
      select.innerHTML = '<option value="">فایلی برای اشتراک وجود ندارد</option>';
      select.disabled = true;
    } else {
      select.disabled = false;
      const current = select.value;
      select.innerHTML = files.map((file) => `<option value="${file.id}">${escapeHtml(file.name)}</option>`).join('');
      if (files.some((f) => f.id === current)) select.value = current;
    }
    const container = $('#sharedLinks');
    if (!links.length) {
      container.innerHTML = '<div class="card"><div class="empty-state">هنوز لینک اشتراکی ساخته نشده است.</div></div>';
      return;
    }
    container.innerHTML = links.map((item) => {
      const url = `https://cloud-panah.ir/s/${item.token}`;
      return `
        <article class="share-card">
          <h3>${escapeHtml(item.fileTitle || 'فایل اشتراکی')}</h3>
          <div class="share-link">${url}</div>
          <div class="share-meta">
            <span class="badge">فعال</span>
            <span>ساخته‌شده در ${formatDate(item.createdAt)}</span>
            <span class="file-actions">
              <button class="mini-btn" type="button" data-copy-link="${item.token}">کپی لینک</button>
              <button class="mini-btn danger" type="button" data-remove-link="${item.id}">حذف لینک</button>
            </span>
          </div>
        </article>
      `;
    }).join('');
  }

  function formatToman(value) {
    return Number(value).toLocaleString('fa-IR');
  }

  function planPriceInfo(plan) {
    if (plan.monthly === 0) return { price: 'رایگان', note: 'برای همیشه رایگان' };
    if (billingCycle === 'yearly') {
      const monthlyEquivalent = Math.round(plan.yearly / 12);
      return {
        price: `${formatToman(plan.yearly)} <small>تومان / سالانه</small>`,
        note: `معادل ${formatToman(monthlyEquivalent)} تومان در ماه`
      };
    }
    return {
      price: `${formatToman(plan.monthly)} <small>تومان / ماهانه</small>`,
      note: 'بدون هزینه پنهان'
    };
  }

  function planCardHtml(plan, mode) {
    const isCurrent = mode === 'app' && currentUser && currentUser.plan === plan.id;
    const { price, note } = planPriceInfo(plan);
    const features = plan.features.map((feature) => `
      <li class="${feature.on ? '' : 'off'}"><span class="mark">${feature.on ? '✓' : '×'}</span><span>${feature.text}</span></li>
    `).join('');
    let cta;
    if (mode === 'app') {
      cta = isCurrent
        ? '<button class="btn btn-ghost plan-cta" type="button" disabled>پلن فعلی شما</button>'
        : `<button class="btn btn-primary plan-cta" type="button" data-choose-plan="${plan.id}">${plan.id === 'base' ? 'تغییر به پلن پایه' : `انتخاب پلن ${plan.name}`}</button>`;
    } else {
      cta = `<button class="btn btn-primary plan-cta" type="button" data-public-plan="${plan.id}">${plan.cta}</button>`;
    }
    const tag = isCurrent ? '<span class="current-tag">پلن فعلی شما</span>' : '';
    return `
      <article class="card price-card ${isCurrent ? 'current' : ''}">
        ${tag}
        <h3>${plan.name}</h3>
        <div class="price">${price}</div>
        <p class="price-note">${note}</p>
        <p class="plan-desc">${plan.desc}</p>
        <ul>${features}</ul>
        ${cta}
      </article>
    `;
  }

  function renderPricing() {
    const publicGrid = $('#publicPricingGrid');
    const appGrid = $('#appPricingGrid');
    if (publicGrid) publicGrid.innerHTML = PLAN_DEFS.map((plan) => planCardHtml(plan, 'public')).join('');
    if (appGrid) appGrid.innerHTML = PLAN_DEFS.map((plan) => planCardHtml(plan, 'app')).join('');
    $$('.billing-toggle .billing-opt').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.billing === billingCycle);
    });
    if (currentUser) {
      const plan = planForUser(currentUser);
      const badge = $('#currentPlanBadge');
      if (badge) badge.textContent = `پلن فعلی: ${plan.name}`;
      const used = storageUsed();
      const quota = quotaBytes();
      const percent = quota > 0 ? Math.min(100, (used / quota) * 100) : 0;
      const meter = $('#planUsageMeter');
      if (meter) meter.style.width = `${percent}%`;
      const usageLabel = $('#planUsageLabel');
      if (usageLabel) usageLabel.textContent = plan.label;
      const usageText = $('#planUsageText');
      if (usageText) {
        usageText.textContent = `${formatBytes(used)} از ${formatBytes(quota)} استفاده شده است (${Math.round(percent).toLocaleString('fa-IR')}٪).`;
      }
    }
  }

  function applyPlan(planId) {
    if (!currentUser) return;
    const plan = PLANS[planId] || PLANS.base;
    const users = getUsers();
    currentUser.plan = plan.id;
    const index = users.findIndex((u) => u.id === currentUser.id);
    if (index >= 0) users[index] = currentUser;
    saveUsers(users);
    updateUserChrome();
    renderStorage();
    renderPricing();
    fillProfile();
    showToast(`پلن شما به «${plan.label}» تغییر کرد.`);
  }

  async function choosePlan(planId) {
    if (!currentUser) return;
    const plan = PLANS[planId];
    if (!plan) return;
    if (currentUser.plan === planId) {
      showToast('این پلن همین حالا فعال است.');
      return;
    }
    if (plan.monthly === 0) {
      const confirmed = await showDialog({
        title: `تغییر به ${plan.label}`,
        message: `آیا می‌خواهید پلن حساب خود را به «${plan.label}» تغییر دهید؟ فضای ذخیره‌سازی شما ${formatBytes(plan.quotaGB * 1024 * 1024 * 1024)} خواهد بود.`,
        confirmText: 'تأیید و تغییر پلن'
      });
      if (!confirmed) return;
      applyPlan(planId);
      return;
    }
    const amount = billingCycle === 'yearly' ? plan.yearly : plan.monthly;
    await showDialog({
      title: 'خرید پلن',
      message: `برای فعال‌سازی «${plan.label}» مبلغ ${formatToman(amount)} تومان است.`,
      confirmText: 'پرداخت و انتقال به درگاه'
    });
  }

  function renderAll() {
    updateUserChrome();
    renderStorage();
    renderRecent();
    renderFiles();
    renderCategories();
    renderShared();
    renderPricing();
  }

  /* ---------- auth ---------- */
  function showAuthError(message) {
    const box = $('#authError');
    box.textContent = message;
    box.classList.toggle('hidden', !message);
  }

  function switchAuth(mode) {
    const login = mode === 'login';
    $('#tabLogin').classList.toggle('active', login);
    $('#tabRegister').classList.toggle('active', !login);
    $('#loginForm').classList.toggle('hidden', !login);
    $('#registerForm').classList.toggle('hidden', login);
    $('#authTitle').textContent = login ? 'ورود به حساب کاربری' : 'ثبت‌نام در کلود پناه';
    showAuthError('');
  }

  function openAuth(mode = 'login', focus = true) {
    $('#authModal').classList.remove('hidden');
    switchAuth(mode);
    if (focus) {
      setTimeout(() => {
        const el = mode === 'login' ? $('#loginEmail') : $('#regName');
        if (el) el.focus();
      }, 30);
    }
  }
  function closeAuth() {
    $('#authModal').classList.add('hidden');
    $('#loginForm').reset();
    $('#registerForm').reset();
    showAuthError('');
  }

  async function loginUser(email, password) {
    const users = getUsers();
    const normalized = email.trim().toLowerCase();
    const user = users.find((u) => u.email === normalized);
    if (!user) return { error: 'ایمیل یا رمز عبور اشتباه است.' };
    const hash = await hashPassword(password, user.salt);
    if (hash !== user.passwordHash) return { error: 'ایمیل یا رمز عبور اشتباه است.' };
    return { user };
  }

  async function registerUser(name, email, password) {
    const users = getUsers();
    const normalized = email.trim().toLowerCase();
    if (users.some((u) => u.email === normalized)) return { error: 'این ایمیل قبلاً ثبت شده است.' };
    const salt = randomHex(16);
    const passwordHash = await hashPassword(password, salt);
    const user = {
      id: newId(),
      name: name.trim(),
      email: normalized,
      salt,
      passwordHash,
      plan: 'base',
      createdAt: Date.now()
    };
    users.push(user);
    saveUsers(users);
    return { user };
  }

  async function enterApp(user) {
    currentUser = user;
    setSession(user.id);
    try { files = await getFilesForUser(user.id); } catch { files = []; showToast('دسترسی به حافظه فایل‌ها ممکن نشد.'); }
    loadUserCollections();
    resetFileFilters();
    $('#publicView').classList.add('hidden');
    $('#appView').classList.remove('hidden');
    $('#sidebar').classList.remove('open');
    $('#menuToggle').setAttribute('aria-expanded', 'false');
    loadSettings();
    fillProfile();
    setView('dashboard');
    renderAll();
  }

  function exitApp() {
    currentUser = null;
    files = [];
    folders = [];
    links = [];
    clearSession();
    closePreview();
    if (!$('#dialogModal').classList.contains('hidden')) closeDialog(null);
    $('#uploadModal').classList.add('hidden');
    $('#appView').classList.add('hidden');
    $('#publicView').classList.remove('hidden');
    $('#sidebar').classList.remove('open');
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  function resetFileFilters() {
    activeFilter = 'all';
    searchTerm = '';
    const search = $('#fileSearch');
    if (search) search.value = '';
    $$('#categoryFilter .chip').forEach((chip) => chip.classList.toggle('active', chip.dataset.filter === 'all'));
  }

  function setView(name) {
    $$('.view').forEach((view) => view.classList.toggle('active', view.id === `view-${name}`));
    $$('.nav-item').forEach((item) => item.classList.toggle('active', item.dataset.view === name));
    const sidebar = $('#sidebar');
    if (sidebar && window.innerWidth <= 820) sidebar.classList.remove('open');
    const toggle = $('#menuToggle');
    if (toggle) toggle.setAttribute('aria-expanded', 'false');
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  /* ---------- dialogs ---------- */
  function showDialog(options) {
    const modal = $('#dialogModal');
    $('#dialogTitle').textContent = options.title || 'تأیید';
    $('#dialogMessage').textContent = options.message || '';
    const input = $('#dialogInput');
    input.classList.toggle('hidden', !options.input);
    input.value = '';
    if (options.placeholder) input.placeholder = options.placeholder;
    $('#dialogConfirm').textContent = options.confirmText || 'تأیید';
    $('#dialogConfirm').className = `btn ${options.danger ? 'btn-danger' : 'btn-primary'}`;
    modal.classList.remove('hidden');
    if (options.input) setTimeout(() => input.focus(), 30);
    return new Promise((resolve) => { dialogResolver = resolve; });
  }
  function closeDialog(result) {
    $('#dialogModal').classList.add('hidden');
    const resolver = dialogResolver;
    dialogResolver = null;
    if (resolver) resolver(result);
  }

  /* ---------- file operations ---------- */
  const UPLOAD_SPEED_BYTES_PER_SECOND = 2 * 1024 * 1024; // 2 MB/s

  function uploadWithProgress(file, index, total) {
    const modal = $('#uploadModal');
    const bar = $('#uploadBar');
    const progress = $('#uploadProgress');
    const percentEl = $('#uploadPercent');
    const bytesEl = $('#uploadBytes');
    const nameEl = $('#uploadFileName');
    const titleEl = $('#uploadTitle');
    titleEl.textContent = total > 1 ? `در حال آپلود فایل ${(index + 1).toLocaleString('fa-IR')} از ${total.toLocaleString('fa-IR')}` : 'در حال آپلود فایل';
    nameEl.textContent = file.name;
    bar.style.width = '0%';
    percentEl.textContent = '۰٪';
    progress.setAttribute('aria-valuenow', '0');
    bytesEl.textContent = `۰ از ${formatBytes(file.size)}`;
    modal.classList.remove('hidden');
    // Ensure the progress bar is painted at least once even for tiny files.
    const duration = Math.max(350, (file.size / UPLOAD_SPEED_BYTES_PER_SECOND) * 1000);
    const started = performance.now();
    return new Promise((resolve) => {
      const tick = () => {
        const elapsed = performance.now() - started;
        const ratio = Math.min(1, elapsed / duration);
        const uploadedBytes = Math.min(file.size, Math.round((file.size * ratio)));
        const percent = Math.round(ratio * 100);
        bar.style.width = `${percent}%`;
        percentEl.textContent = `${percent.toLocaleString('fa-IR')}٪`;
        progress.setAttribute('aria-valuenow', String(percent));
        bytesEl.textContent = `${formatBytes(uploadedBytes)} از ${formatBytes(file.size)}`;
        if (ratio < 1) {
          requestAnimationFrame(tick);
        } else {
          resolve();
        }
      };
      requestAnimationFrame(tick);
    });
  }

  async function handleUpload(fileList) {
    const picked = Array.from(fileList || []);
    if (!picked.length) return;
    let uploaded = 0;
    for (let i = 0; i < picked.length; i++) {
      const file = picked[i];
      if (file.size > 500 * 1024 * 1024) {
        showToast(`حجم فایل «${file.name}» بیش از حد مجاز است.`);
        continue;
      }
      await uploadWithProgress(file, i, picked.length);
      const record = {
        id: newId(),
        userId: currentUser.id,
        name: file.name,
        type: file.type || 'application/octet-stream',
        size: file.size,
        category: categoryForFile(file),
        createdAt: Date.now(),
        blob: file
      };
      try {
        await addFileRecord(record);
        files.push({ ...record, blob: undefined });
        uploaded++;
      } catch (err) {
        showToast(`ذخیره فایل «${file.name}» ناموفق بود.`);
      }
    }
    $('#uploadModal').classList.add('hidden');
    if (uploaded) {
      files.sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0));
      renderAll();
      setView('files');
      showToast(uploaded === 1 ? 'فایل با موفقیت آپلود شد.' : `${uploaded.toLocaleString('fa-IR')} فایل با موفقیت آپلود شد.`);
    }
  }

  async function downloadFile(id) {
    try {
      const record = await getFileRecord(id);
      if (!record || !record.blob) { showToast('فایل موردنظر در دسترس نیست.'); return; }
      const url = URL.createObjectURL(record.blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = record.name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 2000);
      showToast(`دانلود «${record.name}» آغاز شد.`);
    } catch {
      showToast('دانلود فایل ممکن نشد.');
    }
  }

  function cleanupPreview() {
    if (previewUrl) {
      URL.revokeObjectURL(previewUrl);
      previewUrl = null;
    }
    const body = $('#previewBody');
    if (body) {
      body.querySelectorAll('video').forEach((video) => { try { video.pause(); } catch { /* ignore */ } });
      body.innerHTML = '';
    }
  }

  function closePreview() {
    cleanupPreview();
    const modal = $('#previewModal');
    if (modal) modal.classList.add('hidden');
  }

  async function previewFile(id) {
    const meta = files.find((file) => file.id === id);
    if (!meta) return;
    let record = null;
    try { record = await getFileRecord(id); } catch { record = null; }
    if (!record || !record.blob) { showToast('فایل موردنظر در دسترس نیست.'); return; }
    cleanupPreview();
    const title = $('#previewTitle');
    const body = $('#previewBody');
    const metaEl = $('#previewMeta');
    title.textContent = record.name;
    const category = CATEGORY_META[record.category] || CATEGORY_META.other;
    metaEl.textContent = `${category.label} • ${formatBytes(record.size)} • ${formatDate(record.createdAt)}`;
    const type = record.type || '';
    const ext = (record.name.split('.').pop() || '').toLowerCase();
    const isImage = record.category === 'image' || type.startsWith('image/');
    const isVideo = record.category === 'video' || type.startsWith('video/');
    const isText = type.startsWith('text/') || ['txt', 'md', 'csv', 'json', 'log', 'xml', 'html', 'css', 'js'].includes(ext);
    if (isImage) {
      if (!userSettings.preview) {
        body.innerHTML = '<div class="preview-note">نمایش پیش‌نمایش تصاویر در تنظیمات غیرفعال است.</div>';
      } else {
        const img = document.createElement('img');
        previewUrl = URL.createObjectURL(record.blob);
        img.src = previewUrl;
        img.alt = record.name;
        body.appendChild(img);
      }
    } else if (isVideo) {
      if (!userSettings.preview) {
        body.innerHTML = '<div class="preview-note">نمایش پیش‌نمایش تصاویر در تنظیمات غیرفعال است.</div>';
      } else {
        const video = document.createElement('video');
        previewUrl = URL.createObjectURL(record.blob);
        video.src = previewUrl;
        video.controls = true;
        body.appendChild(video);
      }
    } else if (isText) {
      try {
        const text = await record.blob.text();
        const pre = document.createElement('pre');
        pre.textContent = text.slice(0, 20000) + (text.length > 20000 ? '\n…' : '');
        body.appendChild(pre);
      } catch {
        body.innerHTML = '<div class="preview-note">خواندن فایل ممکن نشد.</div>';
      }
    } else {
      body.innerHTML = `<div class="preview-fallback"><span class="file-icon">${category.icon}</span><p>پیش‌نمایش برای این نوع فایل در دسترس نیست.</p></div>`;
    }
    $('#previewModal').classList.remove('hidden');
  }

  async function removeFile(id) {
    const file = files.find((f) => f.id === id);
    if (!file) return;
    const confirmed = await showDialog({
      title: 'حذف فایل',
      message: `آیا از حذف «${file.name}» مطمئن هستید؟`,
      confirmText: 'حذف',
      danger: true
    });
    if (!confirmed) return;
    try {
      await deleteFileRecord(id);
      files = files.filter((f) => f.id !== id);
      const before = links.length;
      links = links.filter((l) => l.fileId !== id);
      if (links.length !== before) saveLinks();
      renderAll();
      showToast('فایل حذف شد.');
    } catch {
      showToast('حذف فایل ممکن نشد.');
    }
  }

  async function createFolder() {
    const name = await showDialog({
      title: 'پوشه جدید',
      message: 'نام پوشه را وارد کنید:',
      input: true,
      placeholder: 'مثلاً اسناد کاری',
      confirmText: 'ساخت پوشه'
    });
    if (name === null) return;
    const trimmed = String(name).trim();
    if (!trimmed) { showToast('نام پوشه نمی‌تواند خالی باشد.'); return; }
    if (folders.some((f) => f.name.toLowerCase() === trimmed.toLowerCase())) {
      showToast('پوشه‌ای با این نام وجود دارد.');
      return;
    }
    folders.push({ id: newId(), name: trimmed, createdAt: Date.now() });
    saveFolders();
    renderAll();
    showToast('پوشه جدید ساخته شد.');
  }

  async function deleteFolder(id) {
    const folder = folders.find((f) => f.id === id);
    if (!folder) return;
    const confirmed = await showDialog({
      title: 'حذف پوشه',
      message: `آیا از حذف پوشه «${folder.name}» مطمئن هستید؟`,
      confirmText: 'حذف',
      danger: true
    });
    if (!confirmed) return;
    folders = folders.filter((f) => f.id !== id);
    saveFolders();
    renderAll();
    showToast('پوشه حذف شد.');
  }

  function createShareLink() {
    if (!files.length) { showToast('ابتدا یک فایل آپلود کنید.'); return; }
    const fileId = $('#shareFileSelect').value;
    const file = files.find((f) => f.id === fileId) || files[0];
    if (!file) return;
    const item = { id: newId(), fileId: file.id, fileTitle: file.name, token: randomHex(8), createdAt: Date.now() };
    links.unshift(item);
    saveLinks();
    renderShared();
    showToast('لینک اشتراک ساخته شد.');
  }

  async function copyLink(token) {
    const url = `https://cloud-panah.ir/s/${token}`;
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(url);
        showToast('لینک اشتراک کپی شد.');
      } else {
        const area = document.createElement('textarea');
        area.value = url;
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        const ok = document.execCommand && document.execCommand('copy');
        area.remove();
        showToast(ok ? 'لینک اشتراک کپی شد.' : `لینک اشتراک: ${url}`);
      }
    } catch {
      showToast(`لینک اشتراک: ${url}`);
    }
  }

  function removeShareLink(id) {
    links = links.filter((l) => l.id !== id);
    saveLinks();
    renderShared();
    showToast('لینک اشتراک حذف شد.');
  }

  /* ---------- profile & settings ---------- */
  function fillProfile() {
    if (!currentUser) return;
    $('#profileName').value = currentUser.name || '';
    $('#profileEmail').value = currentUser.email || '';
    const planName = $('#profilePlanName');
    if (planName) planName.textContent = planForUser(currentUser).label;
  }

  function applySettings() {
    const list = $('#fileList');
    if (list) list.classList.toggle('compact', !!userSettings.compact);
  }

  function loadSettings() {
    if (!currentUser) return;
    const defaults = { notifications: true, autoSync: false, preview: true, compact: false };
    userSettings = { ...defaults, ...loadJSON(userKey('cloudpanah_settings'), {}) };
    $('#setNotifications').checked = !!userSettings.notifications;
    $('#setAutoSync').checked = !!userSettings.autoSync;
    $('#setPreview').checked = !!userSettings.preview;
    $('#setCompact').checked = !!userSettings.compact;
    applySettings();
  }

  function saveSettings() {
    if (!currentUser) return;
    userSettings = {
      notifications: $('#setNotifications').checked,
      autoSync: $('#setAutoSync').checked,
      preview: $('#setPreview').checked,
      compact: $('#setCompact').checked
    };
    saveJSON(userKey('cloudpanah_settings'), userSettings);
    applySettings();
    showToast('تنظیمات ذخیره شد.');
  }

  async function savePassword(event) {
    event.preventDefault();
    if (!currentUser) return;
    const currentPassword = $('#currentPassword').value;
    const newPassword = $('#newPassword').value;
    const newPassword2 = $('#newPassword2').value;
    if (!currentPassword) { showToast('رمز عبور فعلی را وارد کنید.'); return; }
    if (newPassword.length < 8) { showToast('رمز عبور جدید باید حداقل ۸ کاراکتر باشد.'); return; }
    if (newPassword !== newPassword2) { showToast('تکرار رمز عبور جدید مطابقت ندارد.'); return; }
    const currentHash = await hashPassword(currentPassword, currentUser.salt);
    if (currentHash !== currentUser.passwordHash) { showToast('رمز عبور فعلی اشتباه است.'); return; }
    currentUser.salt = randomHex(16);
    currentUser.passwordHash = await hashPassword(newPassword, currentUser.salt);
    const users = getUsers();
    const index = users.findIndex((u) => u.id === currentUser.id);
    if (index >= 0) users[index] = currentUser;
    saveUsers(users);
    $('#passwordForm').reset();
    showToast('رمز عبور با موفقیت تغییر کرد.');
  }

  function saveProfile(event) {
    event.preventDefault();
    if (!currentUser) return;
    const name = $('#profileName').value.trim();
    const email = $('#profileEmail').value.trim().toLowerCase();
    if (!name) { showToast('نام و نام خانوادگی را وارد کنید.'); return; }
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) { showToast('ایمیل معتبر وارد کنید.'); return; }
    const users = getUsers();
    if (users.some((u) => u.id !== currentUser.id && u.email === email)) { showToast('این ایمیل قبلاً ثبت شده است.'); return; }
    currentUser.name = name;
    currentUser.email = email;
    const idx = users.findIndex((u) => u.id === currentUser.id);
    if (idx >= 0) users[idx] = currentUser;
    saveUsers(users);
    updateUserChrome();
    renderStorage();
    renderPricing();
    showToast('اطلاعات حساب ذخیره شد.');
  }

  /* ---------- event binding ---------- */
  function bindPublicEvents() {
    const openLogin = () => openAuth('login');
    const openRegister = () => openAuth('register');
    $('#showLoginBtn').addEventListener('click', openLogin);
    $('#heroLoginBtn').addEventListener('click', openLogin);
    $('#showRegisterBtn').addEventListener('click', openRegister);
    $('#heroRegisterBtn').addEventListener('click', openRegister);
    $('#authCloseBtn').addEventListener('click', closeAuth);
    $('#authModal').addEventListener('click', (e) => { if (e.target === $('#authModal')) closeAuth(); });
    $('#tabLogin').addEventListener('click', () => switchAuth('login'));
    $('#tabRegister').addEventListener('click', () => switchAuth('register'));
    $('#goRegisterLink').addEventListener('click', () => switchAuth('register'));
    $('#goLoginLink').addEventListener('click', () => switchAuth('login'));
    $$('.footer-link').forEach((btn) => {
      btn.addEventListener('click', () => {
        const info = FOOTER_INFO[btn.dataset.info];
        if (!info) return;
        showDialog({ title: info.title, message: info.message, confirmText: 'بستن' });
      });
    });

    $('#loginForm').addEventListener('submit', async (event) => {
      event.preventDefault();
      showAuthError('');
      const email = $('#loginEmail').value.trim();
      const password = $('#loginPassword').value;
      if (!email || !password) { showAuthError('ایمیل و رمز عبور را وارد کنید.'); return; }
      const result = await loginUser(email, password);
      if (result.error) { showAuthError(result.error); return; }
      closeAuth();
      await enterApp(result.user);
      showToast(`خوش آمدید، ${result.user.name || result.user.email}`);
    });

    $('#registerForm').addEventListener('submit', async (event) => {
      event.preventDefault();
      showAuthError('');
      const name = $('#regName').value.trim();
      const email = $('#regEmail').value.trim();
      const password = $('#regPassword').value;
      const password2 = $('#regPassword2').value;
      if (!name) { showAuthError('نام و نام خانوادگی را وارد کنید.'); return; }
      if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) { showAuthError('ایمیل معتبر وارد کنید.'); return; }
      if (password.length < 8) { showAuthError('رمز عبور باید حداقل ۸ کاراکتر باشد.'); return; }
      if (password !== password2) { showAuthError('تکرار رمز عبور مطابقت ندارد.'); return; }
      const result = await registerUser(name, email, password);
      if (result.error) { showAuthError(result.error); return; }
      closeAuth();
      await enterApp(result.user);
      showToast('حساب کاربری با موفقیت ساخته شد.');
    });
  }

  function bindAppEvents() {
    $('#logoutBtn').addEventListener('click', exitApp);
    $('#menuToggle').addEventListener('click', () => {
      const sidebar = $('#sidebar');
      const open = sidebar.classList.toggle('open');
      $('#menuToggle').setAttribute('aria-expanded', String(open));
    });
    $$('.nav-item').forEach((item) => item.addEventListener('click', () => setView(item.dataset.view)));
    $$('[data-goto]').forEach((btn) => btn.addEventListener('click', () => setView(btn.dataset.goto)));
    const fileInput = $('#fileInput');
    const triggerUpload = () => fileInput.click();
    $('#topUploadBtn').addEventListener('click', triggerUpload);
    $('#uploadBtn').addEventListener('click', triggerUpload);
    $('#dashUploadBtn').addEventListener('click', triggerUpload);
    fileInput.addEventListener('change', async () => {
      await handleUpload(fileInput.files);
      fileInput.value = '';
    });
    $('#newFolderBtn').addEventListener('click', createFolder);
    $('#fileSearch').addEventListener('input', (e) => { searchTerm = e.target.value; renderFiles(); });
    $$('#categoryFilter .chip').forEach((chip) => {
      chip.addEventListener('click', () => {
        activeFilter = chip.dataset.filter;
        $$('#categoryFilter .chip').forEach((c) => c.classList.toggle('active', c === chip));
        renderFiles();
      });
    });
    $('#fileList').addEventListener('click', (event) => {
      const previewBtn = event.target.closest('[data-preview]');
      if (previewBtn) { previewFile(previewBtn.dataset.preview); return; }
      const downloadBtn = event.target.closest('[data-download]');
      if (downloadBtn) { downloadFile(downloadBtn.dataset.download); return; }
      const deleteBtn = event.target.closest('[data-delete]');
      if (deleteBtn) removeFile(deleteBtn.dataset.delete);
    });
    $('#folderList').addEventListener('click', (event) => {
      const btn = event.target.closest('[data-folder-delete]');
      if (btn) deleteFolder(btn.dataset.folderDelete);
    });
    $('#createLinkBtn').addEventListener('click', createShareLink);
    $('#sharedLinks').addEventListener('click', (event) => {
      const copyBtn = event.target.closest('[data-copy-link]');
      if (copyBtn) { copyLink(copyBtn.dataset.copyLink); return; }
      const removeBtn = event.target.closest('[data-remove-link]');
      if (removeBtn) removeShareLink(removeBtn.dataset.removeLink);
    });
    $('#profileForm').addEventListener('submit', saveProfile);
    $('#passwordForm').addEventListener('submit', savePassword);
    $('#saveSettingsBtn').addEventListener('click', saveSettings);
    $('#userMenuBtn').addEventListener('click', () => setView('profile'));
    $('#previewCloseBtn').addEventListener('click', closePreview);
    $('#previewModal').addEventListener('click', (e) => { if (e.target === $('#previewModal')) closePreview(); });
    $('#categoryCards').addEventListener('click', (event) => {
      const card = event.target.closest('[data-category]');
      if (!card) return;
      activeFilter = card.dataset.category;
      $$('#categoryFilter .chip').forEach((chip) => chip.classList.toggle('active', chip.dataset.filter === activeFilter));
      setView('files');
      renderFiles();
    });
    $('#dialogCancel').addEventListener('click', () => closeDialog(null));
    $('#dialogConfirm').addEventListener('click', () => {
      const input = $('#dialogInput');
      const value = input.classList.contains('hidden') ? true : input.value;
      closeDialog(value);
    });
    $('#dialogModal').addEventListener('click', (e) => { if (e.target === $('#dialogModal')) closeDialog(null); });
    $('#dialogInput').addEventListener('keydown', (e) => { if (e.key === 'Enter') $('#dialogConfirm').click(); });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        if (!$('#previewModal').classList.contains('hidden')) closePreview();
        if (!$('#authModal').classList.contains('hidden')) closeAuth();
        if (!$('#dialogModal').classList.contains('hidden')) closeDialog(null);
      }
    });
  }

  function bindPricingEvents() {
    document.addEventListener('click', (event) => {
      const billingBtn = event.target.closest('.billing-opt');
      if (billingBtn) {
        billingCycle = billingBtn.dataset.billing === 'yearly' ? 'yearly' : 'monthly';
        renderPricing();
        return;
      }
      const publicPlanBtn = event.target.closest('[data-public-plan]');
      if (publicPlanBtn) {
        openAuth('register');
        return;
      }
      const choosePlanBtn = event.target.closest('[data-choose-plan]');
      if (choosePlanBtn) choosePlan(choosePlanBtn.dataset.choosePlan);
    });
  }

  async function init() {
    bindPublicEvents();
    bindAppEvents();
    bindPricingEvents();
    renderPricing();
    const session = getSession();
    if (session && session.userId) {
      const user = getUsers().find((u) => u.id === session.userId);
      if (user) {
        await enterApp(user);
        return;
      }
      clearSession();
    }
    $('#authModal').classList.add('hidden');
  }

  init();
})();
