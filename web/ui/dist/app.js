// Интерфейс управления Квасом. Без сборщика и внешних библиотек:
// файл вшивается в бинарник и должен открываться на роутере как есть.

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

/* ---------------- Работа с API ---------------- */

class AuthError extends Error {}

async function api(path, { method = 'GET', body } = {}) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
  });
  if (res.status === 401) throw new AuthError('требуется вход');

  const text = await res.text();
  let data = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      throw new Error('сервис вернул неожиданный ответ');
    }
  }
  if (!res.ok) throw new Error(data.error || `ошибка ${res.status}`);
  return data;
}

// Разбор потока server-sent events: операции импорта и обслуживания
// присылают ход выполнения построчно.
async function stream(path, { body, onEvent }) {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body ?? {}),
    credentials: 'same-origin',
  });
  if (res.status === 401) throw new AuthError('требуется вход');
  if (!res.ok) {
    const text = await res.text();
    let msg = `ошибка ${res.status}`;
    try { msg = JSON.parse(text).error || msg; } catch { /* пустой ответ */ }
    throw new Error(msg);
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const chunks = buffer.split('\n\n');
    buffer = chunks.pop();
    for (const chunk of chunks) {
      let event = 'message';
      let data = '';
      for (const line of chunk.split('\n')) {
        if (line.startsWith('event: ')) event = line.slice(7).trim();
        else if (line.startsWith('data: ')) data += line.slice(6);
      }
      if (!data) continue;
      try { onEvent(event, JSON.parse(data)); } catch { /* пропускаем битый кадр */ }
    }
  }
}

/* ---------------- Уведомления ---------------- */

function toast(message, kind = 'ok') {
  const el = document.createElement('div');
  el.className = `toast ${kind}`;
  el.textContent = message;
  $('#toasts').append(el);
  setTimeout(() => el.remove(), kind === 'err' ? 6000 : 3200);
}

// Общая точка обработки ошибок: истёкшая сессия возвращает на экран входа.
function handle(err) {
  if (err instanceof AuthError) {
    showLogin();
    return;
  }
  toast(err.message, 'err');
}

/* ---------------- Вход ---------------- */

let needsSetup = false;

function showLogin() {
  $('#app').classList.add('hidden');
  $('#login').classList.remove('hidden');
  $('#login-pass').focus();
}

function showApp() {
  $('#login').classList.add('hidden');
  $('#app').classList.remove('hidden');
  refreshAll();
}

async function checkAuth() {
  const state = await api('/api/auth/state');
  needsSetup = !state.has_password;

  if (needsSetup) {
    $('#login-title').textContent = 'Первый запуск';
    $('#login-hint').textContent =
      `Придумайте пароль администратора — минимум ${state.min_password_len} символов.`;
    $('#login-pass').placeholder = 'Новый пароль';
    $('#login-pass').autocomplete = 'new-password';
    $('#login-repeat-row').classList.remove('hidden');
    $('#login-submit').textContent = 'Сохранить и войти';
  }

  if (state.authenticated) showApp();
  else showLogin();
}

$('#login-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const pass = $('#login-pass').value;
  const submit = $('#login-submit');
  submit.disabled = true;
  try {
    if (needsSetup) {
      if (pass !== $('#login-pass2').value) throw new Error('пароли не совпадают');
      await api('/api/auth/setup', { method: 'POST', body: { password: pass } });
    } else {
      await api('/api/auth/login', { method: 'POST', body: { password: pass } });
    }
    $('#login-form').reset();
    needsSetup = false;
    showApp();
  } catch (err) {
    toast(err.message, 'err');
  } finally {
    submit.disabled = false;
  }
});

$('#btn-logout').addEventListener('click', async () => {
  try {
    await api('/api/auth/logout', { method: 'POST' });
  } catch { /* выходим в любом случае */ }
  location.reload();
});

/* ---------------- Вкладки ---------------- */

const loaders = {};

function selectTab(name) {
  $$('nav.tabs button').forEach((b) =>
    b.setAttribute('aria-selected', String(b.dataset.tab === name)));
  $$('main section').forEach((s) =>
    s.classList.toggle('hidden', s.dataset.panel !== name));
  loaders[name]?.().catch(handle);
}

$$('nav.tabs button').forEach((b) =>
  b.addEventListener('click', () => selectTab(b.dataset.tab)));

/* ---------------- Обзор ---------------- */

const MODE_NAMES = { vless: 'VLESS', hysteria: 'Hysteria', none: 'не настроен' };

loaders.overview = async () => {
  const s = await api('/api/status');

  $('#hdr-version').textContent = s.version ? `v${s.version}` : '';

  // Пока не пройден kvas setup, операции отклоняются сервисом — говорим об
  // этом сразу, а не после нажатия кнопки.
  $('#setup-warning').classList.toggle('hidden', s.setup_finished !== false);

  const active = s.mode === 'vless' ? s.vless : s.mode === 'hysteria' ? s.hysteria : null;
  const tunnelUp = Boolean(active?.running && active?.tunnel);
  const hdr = $('#hdr-tunnel');
  $('.dot', hdr).className = `dot ${s.mode === 'none' ? '' : tunnelUp ? 'ok' : 'err'}`;
  $('.text', hdr).textContent = s.mode === 'none'
    ? 'туннель не настроен'
    : tunnelUp ? 'туннель работает' : 'туннель недоступен';

  const svcState = (svc) => {
    if (!svc.running) return ['err', 'остановлен'];
    if (!svc.tunnel) return ['warn', 'запущен, порт закрыт'];
    return ['ok', 'работает'];
  };
  const [vlessDot, vlessText] = svcState(s.vless);
  const [hystDot, hystText] = svcState(s.hysteria);

  $('#status-grid').innerHTML = [
    stat('Режим', MODE_NAMES[s.mode] ?? s.mode),
    stat('Доменов в списке', s.hosts),
    stat('Заквасок', s.tags),
    stat('Блокировка рекламы', s.adblock ? 'включена' : 'выключена'),
    statBadge('VLESS', vlessDot, vlessText),
    statBadge('Hysteria', hystDot, hystText),
    statBadge('Интерфейс туннеля',
      !s.interface ? '' : s.interface_up ? 'ok' : 'err',
      s.interface ? `${s.interface}: ${s.interface_up ? 'поднят' : 'лежит'}` : 'не настроен'),
    stat('Резервный канал', s.failover === 'on' ? 'включён' : 'ручной режим'),
    s.subscription_server ? stat('Сервер из подписки', s.subscription_server) : '',
    s.xray_version ? stat('Версия xray', s.xray_version) : '',
  ].join('');
};

const stat = (label, value) =>
  `<div class="stat"><div class="label">${esc(label)}</div><div class="value">${esc(String(value))}</div></div>`;

const statBadge = (label, dot, text) =>
  `<div class="stat"><div class="label">${esc(label)}</div>
   <div class="value" style="font-size:15px"><span class="badge"><span class="dot ${dot}"></span>${esc(text)}</span></div></div>`;

// Обслуживание: init и update отдают вывод потоком.
$$('[data-service]').forEach((btn) => btn.addEventListener('click', async () => {
  const log = $('#service-log');
  log.classList.remove('hidden');
  log.textContent = '';
  $$('[data-service]').forEach((b) => (b.disabled = true));
  try {
    await stream(`/api/service/${btn.dataset.service}`, {
      onEvent: (event, data) => {
        if (event === 'line') appendLog(log, data.line);
        if (event === 'error') appendLog(log, `ОШИБКА: ${data.error}`);
        if (event === 'done') { appendLog(log, 'Готово.'); toast('Операция завершена'); }
      },
    });
    loaders.overview().catch(handle);
  } catch (err) {
    handle(err);
  } finally {
    $$('[data-service]').forEach((b) => (b.disabled = false));
  }
}));

$('#btn-backup').addEventListener('click', async () => {
  try {
    const r = await api('/api/service/backup', { method: 'POST' });
    toast(r.msg);
    if (r.output) {
      const log = $('#service-log');
      log.classList.remove('hidden');
      log.textContent = r.output;
    }
  } catch (err) { handle(err); }
});

function appendLog(el, line) {
  el.textContent += (el.textContent ? '\n' : '') + line;
  el.scrollTop = el.scrollHeight;
}

/* ---------------- Домены ---------------- */

let allHosts = [];

loaders.hosts = async () => {
  const r = await api('/api/hosts');
  allHosts = r.hosts;
  $('#hosts-count').textContent = `(${allHosts.length})`;
  renderHosts();
  await loadNetworks();
};

async function loadNetworks() {
  const r = await api('/api/networks');
  const list = $('#networks-list');
  list.innerHTML = r.networks.length
    ? r.networks.map((n) => `
        <div class="item">
          <span class="name">${esc(n)}</span>
          <button class="btn small danger" data-del-net="${esc(n)}">Удалить</button>
        </div>`).join('')
    : '<div class="empty">Подсетей нет</div>';
}

$('#network-add-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const input = $('#network-input');
  try {
    const r = await api('/api/networks', { method: 'POST', body: { networks: input.value } });
    toast(r.msg);
    input.value = '';
    await loadNetworks();
  } catch (err) { handle(err); }
});

// Готовые наборы подсетей: у Telegram список берётся с его сайта,
// у Discord — зашит, своего списка сервис не публикует.
for (const [id, path] of [['#btn-telegram', 'telegram'], ['#btn-discord', 'discord']]) {
  $(id).addEventListener('click', async () => {
    const btn = $(id);
    const label = btn.textContent;
    btn.disabled = true;
    btn.textContent = 'Загружаем…';
    try {
      const r = await api(`/api/networks/${path}`, { method: 'POST' });
      toast(r.msg);
      await loadNetworks();
    } catch (err) { handle(err); }
    finally {
      btn.disabled = false;
      btn.textContent = label;
    }
  });
}

$('#networks-list').addEventListener('click', async (e) => {
  const net = e.target.dataset?.delNet;
  if (!net) return;
  e.target.disabled = true;
  try {
    const r = await api(`/api/networks/${encodeURIComponent(net)}`, { method: 'DELETE' });
    toast(r.msg);
    await loadNetworks();
  } catch (err) { handle(err); e.target.disabled = false; }
});

function renderHosts() {
  const filter = $('#host-filter').value.trim().toLowerCase();
  const items = filter ? allHosts.filter((h) => h.includes(filter)) : allHosts;
  const list = $('#hosts-list');

  if (!items.length) {
    list.innerHTML = `<div class="empty">${allHosts.length ? 'Ничего не найдено' : 'Список пуст'}</div>`;
    return;
  }
  list.innerHTML = items.map((h) => `
    <div class="item">
      <span class="name">${esc(h)}</span>
      <button class="btn small danger" data-del-host="${esc(h)}">Удалить</button>
    </div>`).join('');
}

$('#host-filter').addEventListener('input', renderHosts);

$('#host-add-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const input = $('#host-input');
  try {
    const r = await api('/api/hosts', { method: 'POST', body: { domain: input.value } });
    toast(r.msg);
    input.value = '';
    await loaders.hosts();
  } catch (err) { handle(err); }
});

$('#hosts-list').addEventListener('click', async (e) => {
  const domain = e.target.dataset?.delHost;
  if (!domain) return;
  if (!confirm(`Удалить ${domain} из списка?`)) return;
  e.target.disabled = true;
  try {
    const r = await api(`/api/hosts/${encodeURIComponent(domain)}`, { method: 'DELETE' });
    toast(r.msg);
    await loaders.hosts();
  } catch (err) { handle(err); e.target.disabled = false; }
});

$('#btn-import').addEventListener('click', async () => {
  const text = $('#import-text').value.trim();
  if (!text) { toast('Список пуст', 'err'); return; }

  const replace = $('#import-replace').checked;
  if (replace && !confirm(
      'Список будет заменён целиком — текущие домены из него уйдут. Продолжить?')) {
    return;
  }

  const log = $('#import-log');
  log.classList.remove('hidden');
  log.textContent = '';
  $('#btn-import').disabled = true;
  try {
    await stream('/api/hosts/import', {
      body: { domains: text, replace },
      onEvent: (event, data) => {
        if (event === 'start') {
          appendLog(log, (data.replace ? 'Заменяем список на ' : 'Добавляем ') +
            `${data.total} доменов` +
            (data.skipped ? `, пропущено некорректных: ${data.skipped}` : ''));
          if (data.backup) appendLog(log, `Копия прежнего списка: ${data.backup}`);
        }
        if (event === 'line') appendLog(log, data.line);
        if (event === 'error') {
          appendLog(log, `ОШИБКА: ${data.error}`);
          if (data.backup) appendLog(log, `Прежний список можно вернуть из ${data.backup}`);
        }
        if (event === 'done') {
          appendLog(log, `Готово: обработано ${data.imported}`);
          toast('Импорт завершён');
          $('#import-text').value = '';
          loaders.hosts().catch(handle);
        }
      },
    });
  } catch (err) {
    handle(err);
  } finally {
    $('#btn-import').disabled = false;
  }
});

/* ---------------- Закваски ---------------- */

loaders.tags = async () => {
  const r = await api('/api/tags');
  const list = $('#tags-list');
  if (!r.tags.length) {
    list.innerHTML = '<div class="empty">Заквасок нет</div>';
    return;
  }
  // Каждая закваска раскрывается: видно, какие домены в неё входят и
  // какие из них уже в защищённом списке.
  list.innerHTML = r.tags.map((t) => {
    const inList = t.domains.filter((d) => d.in_list).length;
    const domains = t.domains
      .map((d) => `<span class="domain${d.in_list ? ' on' : ''}">${esc(d.name)}</span>`)
      .join('');
    return `
      <details class="tag">
        <summary class="item">
          <span class="name">${esc(t.name)}
            <div class="meta">${inList} из ${t.domains.length} доменов в списке</div>
          </span>
          <button class="btn small ${t.enabled ? 'danger' : 'primary'}"
                  data-tag="${esc(t.name)}" data-action="${t.enabled ? 'disable' : 'enable'}">
            ${t.enabled ? 'Выключить' : 'Включить'}
          </button>
        </summary>
        <div class="tag-domains">${domains}</div>
      </details>`;
  }).join('');
};

$('#tags-list').addEventListener('click', async (e) => {
  const { tag, action } = e.target.dataset ?? {};
  if (!tag) return;
  // Кнопка лежит внутри summary: без этого нажатие заодно раскрывало бы
  // или сворачивало закваску.
  e.preventDefault();
  e.target.disabled = true;
  e.target.textContent = 'Применяем…';
  try {
    const r = await api(`/api/tags/${encodeURIComponent(tag)}/${action}`, { method: 'POST' });
    toast(r.msg);
    await loaders.tags();
  } catch (err) { handle(err); await loaders.tags(); }
});


/* ---------------- Подписка ---------------- */

let subState = null;

loaders.subscription = async () => {
  subState = await api('/api/subscription');
  renderSubscription();
};

// liveStatusText описывает последнюю проверку связи одной строкой.
function liveStatusText(s) {
  if (!s.live_check) return 'выключена';
  if (!s.live_at) return 'ещё не проверялась';
  if (s.live_ok) {
    const ms = s.live_ms ? ` · ${Math.round(s.live_ms)} мс` : '';
    return `${s.live_at} · есть${ms}`;
  }
  return `${s.live_at} · ${s.live_error || 'нет связи'}`;
}

// fetchStatusText — состояние загрузки подписки одной строкой для сводки.
function fetchStatusText(s) {
  if (!s.configured) return 'ссылка не задана';
  if (!s.fetch_tried) return 'ещё не скачивалась';
  if (s.fetch_ok) return `скачана ${s.fetch_at || ''}`.trim();
  return 'не скачивается';
}

// renderFetchNotice показывает полосу, когда подписка перестала
// скачиваться. Раньше такие сбои были видны только в журнале роутера:
// интерфейс продолжал показывать старые результаты проверки, и понять,
// что ссылка умерла, было нельзя.
function renderFetchNotice(s) {
  const box = $('#sub-fetch-notice');
  if (!s.configured || !s.fetch_tried || s.fetch_ok) {
    box.className = 'hidden';
    box.innerHTML = '';
    return;
  }

  const parts = [];
  if (s.fetch_fails > 1) parts.push(`неудач подряд: ${s.fetch_fails}`);
  parts.push(s.fetch_ok_at
    ? `последний раз скачивалась ${s.fetch_ok_at}`
    : 'ни разу не скачивалась');
  if (s.fetch_at) parts.push(`последняя попытка ${s.fetch_at}`);

  box.className = 'notice';
  box.innerHTML = `
    <div class="title"><span class="dot err"></span>Подписка не скачивается</div>
    <div class="reason">${esc(s.fetch_error || 'причина неизвестна')}</div>
    ${s.fetch_hint ? `<div class="advice">${esc(s.fetch_hint)}</div>` : ''}
    <div class="meta">${esc(parts.join(' · '))}</div>`;
}

function renderSubscription() {
  const s = subState;

  $('#sub-url-current').textContent = s.configured
    ? `Текущая ссылка: ${s.url_masked}`
    : 'Ссылка ещё не задана';

  $('#sub-enabled').checked = s.enabled;
  $('#sub-autoapply').checked = s.auto_apply;
  $('#sub-time').value = normalizeTime(s.check_time);
  $('#sub-topn').value = String(s.speed_top_n);
  $('#sub-live').checked = s.live_check;
  $('#sub-meta').checked = s.meta_check;
  $('#sub-live-every').value = String(s.live_every_minutes || 5);
  $('#sub-live-status').textContent = liveStatusText(s);

  $('#sub-status').innerHTML = [
    stat('Активный сервер', s.active_name || 'не выбран'),
    stat('Переключён', s.applied_at || '—'),
    stat('Связь через туннель', s.live_check ? liveStatusText(s) : 'не проверяется'),
    stat('Последняя проверка', s.last_check || 'ещё не было'),
    stat('Следующая проверка', s.next_check || (s.enabled ? '—' : 'выключена')),
    stat('Подписка', fetchStatusText(s)),
  ].join('');

  renderFetchNotice(s);

  if (s.last_error) {
    $('#sub-status').insertAdjacentHTML('beforeend',
      `<div class="stat" style="grid-column:1/-1">
         <div class="label">Последняя ошибка</div>
         <div class="value" style="font-size:14px">${esc(s.last_error)}</div>
       </div>`);
  }

  renderSubResults(s.results ?? []);
}

// Время из состояния приходит как «4:30», а полю нужно «04:30».
function normalizeTime(value) {
  const [h = '4', m = '30'] = String(value || '').split(':');
  return `${h.padStart(2, '0')}:${m.padStart(2, '0')}`;
}

function renderSubResults(results) {
  const list = $('#sub-results');
  if (!results.length) {
    list.innerHTML = '<div class="empty">Проверок ещё не было</div>';
    return;
  }
  list.innerHTML = results.map((r) => {
    const active = r.key === subState?.active_key;
    let metrics;
    if (r.error) {
      metrics = `<span style="color:var(--err)">узел недоступен: ${esc(shortError(r.error))}</span>`;
    } else if (r.tunnel_error) {
      metrics = `<span style="color:var(--err)">туннель не работает: ${esc(shortError(r.tunnel_error))}</span>`;
    } else {
      // Показываем задержку через туннель — она и определяет, как быстро
      // открываются сайты. Отклик самого узла у всех серверов одинаков.
      const ping = r.tunnel_ms
        ? `${Math.round(r.tunnel_ms)} мс`
        : `${Math.round(r.latency_ms)} мс до узла`;
      const speed = r.speed_mbps
        ? `${r.speed_mbps.toFixed(1)} Мбит/с${r.speed_stale ? ' (прошлый замер)' : ''}`
        : r.speed_error
          ? `скорость не измерена: ${esc(shortError(r.speed_error))}`
          : 'скорость ещё не мерили';
      metrics = `${ping} · ${speed}${metaText(r)}`;
    }

    return `
      <div class="item">
        <span class="name">${esc(r.name)}
          <div class="meta">${esc(r.address)}:${r.port} — ${metrics}</div>
        </span>
        ${renderHistory(r.key)}
        <span class="action">${active
          ? '<span class="badge"><span class="dot ok"></span>активен</span>'
          : `<button class="btn small" data-apply="${esc(r.key)}"${r.error ? ' disabled' : ''}>Применить</button>`}</span>
      </div>`;
  }).join('');
}

// metaText показывает доступность Meta у сервера. Пустая строка, если
// её не мерили: отсутствие замера и ноль удачных попыток — разные вещи.
function metaText(r) {
  if (!r.meta_tries) return '';
  const rate = r.meta_ok / r.meta_tries;
  const color = rate >= 0.9 ? '' : rate >= 0.7 ? 'var(--warn)' : 'var(--err)';
  const body = `Instagram ${r.meta_ok} из ${r.meta_tries}`;
  return ` · ${color ? `<span style="color:${color}">${body}</span>` : body}`;
}

// renderHistory рисует последние дни столбиками: сверху задержка через
// туннель, снизу скорость. Дни без замеров показываются пустыми — по ним
// видно, что сервер в тот день не отвечал.
function renderHistory(key) {
  // Даже когда замеров нет, столбики рисуются пустыми: иначе строка была бы
  // уже остальных, и колонки в таблице разъезжались бы.
  const points = subState?.history?.[key] ?? [];
  const byDate = new Map(points.map((p) => [p.date, p]));
  const today = new Date();
  const days = [];

  for (let back = HISTORY_DAYS - 1; back >= 0; back--) {
    const d = new Date(today);
    d.setDate(d.getDate() - back);
    const iso = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
    const point = byDate.get(iso);
    days.push(`
      <div class="day${back === 0 ? ' today' : ''}${point ? '' : ' empty-day'}">
        <div class="date">${pad(d.getDate())}.${pad(d.getMonth() + 1)}</div>
        <div class="ping">${point?.tunnel_ms ? Math.round(point.tunnel_ms) : '—'}</div>
        <div class="speed">${point?.speed_mbps ? point.speed_mbps.toFixed(0) : '—'}</div>
      </div>`);
  }
  return `<span class="history" title="сверху задержка в мс, снизу скорость в Мбит/с">${days.join('')}</span>`;
}

const HISTORY_DAYS = 5;
const pad = (n) => String(n).padStart(2, '0');

// Ошибки от xray и сети бывают многострочными — в списке нужна одна строка.
function shortError(text) {
  const line = String(text).split('\n')[0];
  return line.length > 90 ? `${line.slice(0, 90)}…` : line;
}

$('#sub-url-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const url = $('#sub-url').value.trim();
  if (!url) { toast('Вставьте ссылку на подписку', 'err'); return; }
  try {
    subState = await api('/api/subscription', { method: 'POST', body: { url } });
    $('#sub-url').value = '';
    renderSubscription();
    toast('Ссылка сохранена');
  } catch (err) { handle(err); }
});

$('#sub-save-schedule').addEventListener('click', async () => {
  try {
    subState = await api('/api/subscription', {
      method: 'POST',
      body: {
        enabled: $('#sub-enabled').checked,
        auto_apply: $('#sub-autoapply').checked,
        check_time: $('#sub-time').value || '04:30',
        speed_top_n: Number($('#sub-topn').value),
        meta_check: $('#sub-meta').checked,
      },
    });
    renderSubscription();
    toast('Расписание сохранено');
  } catch (err) { handle(err); }
});

// Проверка одного адреса через серверы подписки: показывает, через какие
// из них сайт открывается, и позволяет сразу переключиться на рабочий.
const siteSeen = new Map();

$('#site-check-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const url = $('#site-url').value.trim();
  if (!url) return;

  const btn = $('#site-check-form').querySelector('button');
  const progress = $('#site-progress');
  siteSeen.clear();
  renderSiteResults();

  btn.disabled = true;
  progress.textContent = 'Проверяем…';
  try {
    await stream('/api/subscription/sitecheck', {
      body: { url },
      onEvent: (event, data) => {
        if (event === 'result') {
          siteSeen.set(data.key, data);
          const ok = [...siteSeen.values()].filter((r) => r.ok).length;
          progress.textContent = `Проверено ${siteSeen.size}, открывается через ${ok}`;
          renderSiteResults();
        }
        if (event === 'done') progress.textContent = `Готово: ${siteSeen.size} серверов`;
        if (event === 'error') { progress.textContent = ''; toast(data.error, 'err'); }
      },
    });
  } catch (err) { progress.textContent = ''; handle(err); }
  finally { btn.disabled = false; }
});

function renderSiteResults() {
  const list = $('#site-results');
  const items = [...siteSeen.values()];
  if (!items.length) { list.innerHTML = ''; return; }

  // Сначала те, через которые сайт открывается, и самые быстрые.
  items.sort((a, b) => (b.ok - a.ok) || (a.latency_ms - b.latency_ms));
  list.innerHTML = items.map((r) => {
    const active = r.key === subState?.active_key;
    const status = r.ok
      ? `<span style="color:var(--ok)">открывается · ${Math.round(r.latency_ms)} мс</span>`
      : `<span style="color:var(--muted)">${esc(r.error || 'не открывается')}</span>`;
    const action = active
      ? '<span class="action meta">активен</span>'
      : (r.ok
        ? `<button class="btn small action" data-site-apply="${esc(r.key)}">Применить</button>`
        : '<span class="action"></span>');
    return `
      <div class="item">
        <span class="name">${esc(r.name)}
          <div class="meta">${status}</div>
        </span>
        ${action}
      </div>`;
  }).join('');
}

$('#site-results').addEventListener('click', async (e) => {
  const key = e.target.dataset?.siteApply;
  if (!key) return;
  e.target.disabled = true;
  e.target.textContent = 'Переключаем…';
  try {
    const r = await api('/api/subscription/apply', { method: 'POST', body: { key } });
    subState = r.state;
    toast(r.msg);
    renderSubscription();
    renderSiteResults();
  } catch (err) { handle(err); await loaders.subscription(); }
});

$('#sub-save-live').addEventListener('click', async () => {
  try {
    subState = await api('/api/subscription', {
      method: 'POST',
      body: {
        live_check: $('#sub-live').checked,
        live_every_minutes: Number($('#sub-live-every').value),
      },
    });
    renderSubscription();
    toast($('#sub-live').checked ? 'Контроль связи включён' : 'Контроль связи выключен');
  } catch (err) { handle(err); }
});

$('#sub-check').addEventListener('click', async () => {
  const btn = $('#sub-check');
  const progress = $('#sub-progress');
  const seen = new Map();

  btn.disabled = true;
  progress.textContent = 'Проверяем…';
  try {
    await stream('/api/subscription/check', {
      onEvent: (event, data) => {
        if (event === 'result') {
          // Один сервер приходит дважды: после замера задержки и скорости.
          seen.set(data.key, data);
          progress.textContent = `Проверено серверов: ${seen.size}`;
          renderSubResults([...seen.values()]);
        }
        if (event === 'error') {
          progress.textContent = '';
          toast(data.error, 'err');
        }
        if (event === 'done') {
          subState = data.state;
          progress.textContent = '';
          renderSubscription();
          toast('Проверка завершена');
        }
      },
    });
  } catch (err) {
    progress.textContent = '';
    handle(err);
  } finally {
    btn.disabled = false;
  }
});

$('#sub-results').addEventListener('click', async (e) => {
  const key = e.target.dataset?.apply;
  if (!key) return;
  e.target.disabled = true;
  e.target.textContent = 'Переключаем…';
  try {
    const r = await api('/api/subscription/apply', { method: 'POST', body: { key } });
    subState = r.state;
    renderSubscription();
    toast(r.msg);
  } catch (err) {
    handle(err);
    renderSubResults(subState?.results ?? []);
  }
});

/* ---------------- Устройства ---------------- */


const ROUTE_NAMES = { full: 'весь трафик', list: 'по списку', exclude: 'мимо туннеля' };

loaders.routes = async () => {
  const [routes, devices, full] = await Promise.all([
    api('/api/routes'),
    api('/api/routes/devices'),
    api('/api/fulltunnel'),
  ]);

  renderFullTunnel(full);

  $('#devices').innerHTML = devices.devices
    .map((d) => `<option value="${esc(d.ip)}">${esc(d.name || d.ip)}</option>`).join('');

  const list = $('#routes-list');
  if (!routes.routes.length) {
    list.innerHTML = '<div class="empty">Правил нет — все устройства работают по общему режиму</div>';
    return;
  }
  list.innerHTML = routes.routes.map((r) => `
    <div class="item">
      <span class="name">${esc(r.ip)}
        <div class="meta">${esc(r.device || 'устройство неизвестно')} · ${esc(ROUTE_NAMES[r.type] ?? r.type)}</div>
      </span>
      <button class="btn small danger" data-route-type="${esc(r.type)}" data-route-ip="${esc(r.ip)}">Удалить</button>
    </div>`).join('');
};

// renderFullTunnel показывает не только выбор пользователя, но и то, стоит
// ли правило на самом деле: они расходятся, если таблицы пересоздали.
function renderFullTunnel(s) {
  $('#full-tunnel').checked = s.enabled;
  const state = $('#full-tunnel-state');
  if (s.error) {
    state.textContent = s.error;
    return;
  }
  if (!s.enabled) {
    state.textContent = 'Сейчас в туннель уходят только домены из списка';
    return;
  }
  const excluded = s.excluded?.length
    ? ` · мимо туннеля: ${s.excluded.join(', ')}`
    : '';
  state.textContent = s.applied
    ? `Включено на ${s.iface}${excluded}`
    : 'Включено, но правило не применилось — проверьте, настроен ли Квас';
}

$('#full-tunnel').addEventListener('change', async (e) => {
  const box = e.target;
  const enabled = box.checked;
  box.disabled = true;
  try {
    const r = await api('/api/fulltunnel', { method: 'POST', body: { enabled } });
    toast(r.msg);
    renderFullTunnel(await api('/api/fulltunnel'));
  } catch (err) {
    box.checked = !enabled;
    handle(err);
  } finally {
    box.disabled = false;
  }
});

$('#route-add-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  try {
    const r = await api('/api/routes', {
      method: 'POST',
      body: { type: $('#route-type').value, ip: $('#route-ip').value },
    });
    toast(r.msg);
    $('#route-ip').value = '';
    await loaders.routes();
  } catch (err) { handle(err); }
});

$('#routes-list').addEventListener('click', async (e) => {
  const { routeType, routeIp } = e.target.dataset ?? {};
  if (!routeIp) return;
  e.target.disabled = true;
  try {
    const r = await api(`/api/routes/${routeType}/${encodeURIComponent(routeIp)}`, { method: 'DELETE' });
    toast(r.msg);
    await loaders.routes();
  } catch (err) { handle(err); e.target.disabled = false; }
});

/* ---------------- Реклама ---------------- */

loaders.adblock = async () => {
  const [status, blocked] = await Promise.all([
    api('/api/adblock'),
    api('/api/adblock/blocked'),
  ]);

  $('#adblock-toggle').checked = status.enabled;
  $('#adblock-state').textContent = status.enabled ? 'включена' : 'выключена';

  const list = $('#blocked-list');
  list.innerHTML = blocked.sites.length
    ? blocked.sites.map((d) => `
        <div class="item">
          <span class="name">${esc(d)}</span>
          <button class="btn small danger" data-unblock="${esc(d)}">Разблокировать</button>
        </div>`).join('')
    : '<div class="empty">Заблокированных сайтов нет</div>';
};

$('#adblock-toggle').addEventListener('change', async (e) => {
  const enabled = e.target.checked;
  e.target.disabled = true;
  try {
    const r = await api('/api/adblock', { method: 'POST', body: { enabled } });
    toast(r.msg);
  } catch (err) {
    handle(err);
    e.target.checked = !enabled;
  } finally {
    e.target.disabled = false;
    loaders.adblock().catch(handle);
  }
});

$('#blocked-add-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const input = $('#blocked-input');
  try {
    const r = await api('/api/adblock/blocked', { method: 'POST', body: { domain: input.value } });
    toast(r.msg);
    input.value = '';
    await loaders.adblock();
  } catch (err) { handle(err); }
});

$('#blocked-list').addEventListener('click', async (e) => {
  const domain = e.target.dataset?.unblock;
  if (!domain) return;
  e.target.disabled = true;
  try {
    const r = await api(`/api/adblock/blocked/${encodeURIComponent(domain)}`, { method: 'DELETE' });
    toast(r.msg);
    await loaders.adblock();
  } catch (err) { handle(err); e.target.disabled = false; }
});

/* ---------------- Настройки ---------------- */

$('#password-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  try {
    const r = await api('/api/auth/password', {
      method: 'POST',
      body: { current: $('#pass-current').value, new: $('#pass-new').value },
    });
    toast(r.msg);
    // Смена пароля завершает все сессии — возвращаемся ко входу.
    setTimeout(() => location.reload(), 1200);
  } catch (err) { handle(err); }
});

/* ---------------- Обновление Кваса ---------------- */

let updateLatest = null;

async function loadUpdate(check = false) {
  const data = await api(`/api/update${check ? '?check=1' : ''}`);
  updateLatest = data.latest ?? null;

  const cards = [stat('Установлена', data.installed || 'неизвестно')];
  if (data.latest) cards.push(stat('Доступна', data.latest));
  if (data.check_error) cards.push(stat('Проверка не удалась', shortError(data.check_error)));
  $('#update-status').innerHTML = cards.join('');

  $('#btn-update-install').classList.toggle('hidden', !data.update_available);
  if (data.update_available) {
    $('#btn-update-install').textContent = `Обновить до ${data.latest}`;
  } else if (check && data.latest) {
    toast('Установлена последняя версия');
  }
}

$('#btn-update-check').addEventListener('click', async () => {
  const btn = $('#btn-update-check');
  btn.disabled = true;
  btn.textContent = 'Проверяем…';
  try {
    await loadUpdate(true);
  } catch (err) { handle(err); }
  finally {
    btn.disabled = false;
    btn.textContent = 'Проверить обновление';
  }
});

$('#btn-update-install').addEventListener('click', async () => {
  if (!confirm(
      `Пакет будет обновлён до ${updateLatest}. Веб-интерфейс перезапустится и будет ` +
      'недоступен около минуты; туннель при этом продолжит работать. Продолжить?')) {
    return;
  }

  const log = $('#update-log');
  log.classList.remove('hidden');
  log.textContent = '';
  $('#btn-update-install').disabled = true;
  try {
    await stream('/api/update/install', {
      onEvent: (event, data) => {
        if (event === 'line') appendLog(log, data.line);
        if (event === 'error') {
          appendLog(log, `ОШИБКА: ${data.error}`);
          toast(data.error, 'err');
        }
        if (event === 'done') {
          appendLog(log, data.msg);
          if (data.updated) {
            if (data.log) appendLog(log, `Журнал установки: ${data.log}`);
            waitForRestart(log);
          } else {
            toast(data.msg);
          }
        }
      },
    });
  } catch (err) { handle(err); }
  finally { $('#btn-update-install').disabled = false; }
});

// Во время установки сервис останавливается, и запросы падают. Ждём, пока
// он снова начнёт отвечать, и перезагружаем страницу — иначе в браузере
// останется старый интерфейс от прежней версии.
async function waitForRestart(log) {
  appendLog(log, 'ждём перезапуска…');
  for (let attempt = 0; attempt < 60; attempt++) {
    await new Promise((r) => setTimeout(r, 3000));
    try {
      const res = await fetch('/api/auth/state', { cache: 'no-store' });
      if (res.ok) {
        appendLog(log, 'сервис поднялся, перезагружаем страницу');
        setTimeout(() => location.reload(), 1200);
        return;
      }
    } catch {
      // Сервис ещё не поднялся — это ожидаемо, продолжаем ждать.
    }
  }
  appendLog(log, 'сервис не ответил за три минуты — проверьте журнал установки');
}

/* ---------------- Клиент xray ---------------- */

let xrayLatest = null;

async function loadXray(check = false) {
  const data = await api(`/api/xray${check ? '?check=1' : ''}`);
  xrayLatest = data.latest ?? null;

  const cards = [stat('Установлена', data.installed || 'не найден')];
  if (data.latest) {
    cards.push(stat('Последняя', `${data.latest}${data.published ? ` от ${data.published}` : ''}`));
  }
  if (data.check_error) {
    cards.push(stat('Проверка не удалась', shortError(data.check_error)));
  }
  $('#xray-status').innerHTML = cards.join('');

  // Кнопка обновления появляется, только когда есть куда обновляться.
  $('#btn-xray-update').classList.toggle('hidden', !data.update_available);
  if (data.update_available) {
    $('#btn-xray-update').textContent = `Обновить до ${data.latest}`;
  } else if (check && data.latest) {
    toast('Установлена последняя версия');
  }
}

$('#btn-xray-check').addEventListener('click', async () => {
  const btn = $('#btn-xray-check');
  btn.disabled = true;
  btn.textContent = 'Проверяем…';
  try {
    await loadXray(true);
  } catch (err) { handle(err); }
  finally {
    btn.disabled = false;
    btn.textContent = 'Проверить обновление';
  }
});

$('#btn-xray-update').addEventListener('click', async () => {
  if (!confirm(
      `Клиент будет заменён на ${xrayLatest}, туннель перезапустится — связь прервётся на несколько секунд. ` +
      'Прежняя версия сохранится и вернётся автоматически, если туннель не поднимется. Продолжить?')) {
    return;
  }

  const log = $('#xray-log');
  log.classList.remove('hidden');
  log.textContent = '';
  $('#btn-xray-update').disabled = true;
  try {
    await stream('/api/xray/update', {
      onEvent: (event, data) => {
        if (event === 'line') appendLog(log, data.line);
        if (event === 'error') {
          appendLog(log, `ОШИБКА: ${data.error}`);
          toast(data.error, 'err');
        }
        if (event === 'done') {
          appendLog(log, data.msg);
          toast(data.msg);
          loadXray().catch(handle);
          loaders.overview().catch(handle);
        }
      },
    });
  } catch (err) { handle(err); }
  finally { $('#btn-xray-update').disabled = false; }
});

$('#btn-logs').addEventListener('click', () => loaders.settings().catch(handle));

loaders.settings = async () => {
  // Версии показываем сразу, а на GitHub ходим только по кнопке.
  await loadUpdate();
  await loadXray();
  const r = await api('/api/logs?lines=200');
  $('#logs-view').textContent = r.lines.length ? r.lines.join('\n') : 'Журнал пуст';
  $('#logs-view').scrollTop = $('#logs-view').scrollHeight;
};

/* ---------------- Общее ---------------- */

function esc(s) {
  return String(s).replace(/[&<>"']/g, (c) =>
    ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function refreshAll() {
  const current = $$('nav.tabs button').find((b) => b.getAttribute('aria-selected') === 'true');
  selectTab(current?.dataset.tab ?? 'overview');
}

checkAuth().catch((err) => {
  if (err instanceof AuthError) showLogin();
  else { toast(err.message, 'err'); showLogin(); }
});
