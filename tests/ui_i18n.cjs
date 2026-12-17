const { execFileSync } = require('node:child_process')
const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')
const { pathToFileURL } = require('node:url')

// Run inside the actual embedded UI with a fresh browser profile and no CPA server.
async function testPage() {
  function check(condition, message) {
    if (!condition) throw Error(document.documentElement.lang + ' ' + message)
  }
  function change(value) {
    language.value = value
    language.dispatchEvent(new Event('change'))
  }
  function panel(value) {
    localStorage.setItem('cli-proxy-language', value)
    window.dispatchEvent(new StorageEvent('storage', { key: 'cli-proxy-language' }))
  }
  const pause = () => new Promise(resolve => setTimeout(resolve, 10))
  parent.document.body.dataset.result = 'Waiting for initial login check'
  while (busy) await pause()
  check(window.loginDatabase === 'cpa-api-key-manager', 'remembered login database')
  check(document.documentElement.lang === 'ko', 'initial CPA language')
  panel('zh-TW')
  check($('#secret').placeholder === 'CPA 管理金鑰', 'plain CPA preference')
  change('ru')
  panel('{"language":"en"}')
  check($('#login h2').textContent === 'Подключение к CPA', 'manual override')
  check(localStorage.getItem('cpa-api-key-manager-language') === 'ru', 'saved preference')
  change('')
  check($('#login h2').textContent === 'Connect to CPA', 'return to auto')
  check(localStorage.getItem('cpa-api-key-manager-language') === null, 'removed override')
  panel('unsupported')
  for (const [source, expected] of [['zh-HK', 'zh-TW'], ['zh-Hant', 'zh-TW'], ['zh-SG', 'zh-CN'], ['de', 'en']]) {
    Object.defineProperty(navigator, 'languages', { value: [source], configurable: true })
    window.dispatchEvent(new Event('languagechange'))
    check(document.documentElement.lang === expected, 'browser fallback ' + source)
  }
  const sample = 'Без подписи <span>中</span>'
  const dataDir = '/plugins/data/<em>測試</em>/' + 'a'.repeat(100)
  const json = data => ({ ok: true, json: async () => data })
  window.fetch = async path => {
    if (path === managerPath) return json([
      { id: 'one', mask: '***1', label: sample, disabled: true },
      { id: 'two', mask: '***2', label: '', disabled: false },
    ])
    if (path === settingsPath) return json({ enabled: true, url: 'https://example.org', hasPassword: true, dataDir })
    return json({ error: 'Keeper returned HTTP 503' })
  }
  $('#secret').value = 'demo'
  $('#login').requestSubmit()
  await pause()
  const titles = { en:'Client keys', ru:'Клиентские ключи', 'zh-CN':'客户端密钥', 'zh-TW':'用戶端金鑰',
    vi:'Khóa ứng dụng khách', ko:'클라이언트 키', tr:'İstemci anahtarları' }
  check(Object.keys(messages).length === Object.keys(titles).length, 'language list')
  check($('#rows .pill').textContent === 'Disabled', 'initial dynamic row')
  for (const [code, title] of Object.entries(titles)) {
    change(code)
    const m = messages[code]
    for (const key of Object.keys(messages.en)) check(m[key]?.trim(), 'missing translation ' + key)
    check(document.documentElement.lang === code && $('#tools h1').textContent === title, 'localized title')
    check($('#rows .pill').textContent === m.off, 'key state')
    check($('#rows .label span').textContent === sample, 'user data')
    check($('#rows .label button').getAttribute('aria-label') === m.edit, 'accessible action')
    check($('.keeper-state').dataset.tip.includes(m.keeperHTTP + ' 503'), 'Keeper error')
    check($('#refresh').dataset.tip === m.refresh, 'refresh tooltip')
    check(translateServerError('Key not found') === m.missingKey, 'management error')
    check(document.body.scrollWidth <= innerWidth, 'horizontal overflow')
  }
  const refresh = $('#refresh')
  refresh.focus()
  await new Promise(resolve => setTimeout(resolve, 900))
  check(tip.hidden, 'tooltip appeared too early')
  refresh.querySelector('svg').dispatchEvent(new PointerEvent('pointermove', { bubbles: true, pointerType: 'mouse' }))
  await new Promise(resolve => setTimeout(resolve, 200))
  check(!tip.hidden && tip.textContent === refresh.dataset.tip, 'tooltip missing after one second')
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
  check(tip.hidden, 'Escape did not dismiss tooltip')
  $('#rows .label button').click()
  $('#rows .label input').value = 'draft'
  change('vi')
  check($('#rows .label input').value === 'draft', 'inline draft preserved')
  check($('#rows .label input').placeholder === 'Nhãn', 'inline placeholder')
  $('#add').click()
  $('#name').value = 'draft'
  $('#generate').click()
  const key = $('#value').value
  change('ru')
  check($('#value').value === key && $('#name').value === 'draft', 'creation draft preserved')
  check($('#strength').textContent === 'Надёжный', 'localized strength')
  dialog.close()
  $('.settings').click()
  await pause()
  for (const code of Object.keys(titles)) {
    change(code)
    check(!$('#storage').hidden && $('#storage span').textContent === messages[code].dataDir, 'data directory label')
    check($('#data-dir').textContent === dataDir && !$('#data-dir').childElementCount, 'literal data directory')
    check(document.body.scrollWidth <= innerWidth, 'data directory causes horizontal overflow')
  }
  $('#keeper-password').value = 'draft'
  change('en')
  check($('#keeper-password').value === 'draft', 'Keeper draft preserved')
  check($('#keeper-password').placeholder === 'Password saved', 'Keeper password hint')
}

const chrome = process.env.CHROME_PATH || (process.platform === 'win32'
  ? 'C:/Program Files/Google/Chrome/Application/chrome.exe' : 'google-chrome')
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'manager-ui-'))
try {
  const ui = fs.readFileSync(path.join(__dirname, '..', 'src', 'ui.html'), 'utf8')
  const file = path.join(tmp, 'ui.html')
  const page = ui.replace('<html lang="en">', '<html lang="en" data-keeper>')
    .replace('<script>', `<script>
      localStorage.setItem('cli-proxy-language', '{"state":{"language":"ko"}}')
      // Avoid real IndexedDB I/O under Chrome's virtual clock.
      indexedDB.open = name => {
        window.loginDatabase = name
        throw Error('Storage disabled')
      }
    </script><script>`)
    .replace('</html>', () => `<script>
      (${testPage})().then(() => parent.document.body.dataset.result = 'passed ' + innerWidth,
        error => parent.document.body.dataset.result = error.message)
    </script></html>`)
  for (const width of [390, 1180]) {
    const src = page.replaceAll('&', '&amp;').replaceAll('"', '&quot;')
    fs.writeFileSync(file, `<!doctype html><iframe width="${width}" height="800" srcdoc="${src}"></iframe>`)
    const output = execFileSync(chrome, [
      '--headless', '--disable-gpu', '--disable-extensions', '--no-first-run', '--disable-background-networking',
      '--user-data-dir=' + path.join(tmp, 'profile-' + width), '--virtual-time-budget=3000',
      '--dump-dom', pathToFileURL(file).href,
    ], { encoding: 'utf8', timeout: 30000, windowsHide: true })
    const result = output.match(/<body[^>]*data-result="([^"]+)"/)?.[1]
    if (!result?.startsWith('passed ')) throw Error(result || 'Browser test did not complete')
    console.log('Api Key Manager UI passed all seven locales at width ' + result.slice(7))
  }
} finally {
  fs.rmSync(tmp, { recursive: true, force: true, maxRetries: 3 })
}
