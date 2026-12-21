const copy = {
  en: ['Connect your browser', 'Open the approval tool on the host computer. Copy the fingerprint below and paste it there. Connect within two minutes of approval.', 'Only approve a fingerprint from a page you opened yourself.', 'Connect', 'Approve the fingerprint again on the host computer.'],
  ko: ['브라우저 연결', '호스트에서 승인 프로그램을 열고 아래 지문을 복사해 붙여 넣으세요. 승인 후 2분 안에 연결하세요.', '본인이 연 화면의 지문만 승인하세요.', '연결', '호스트에서 지문을 다시 승인해 주세요.'],
  ja: ['ブラウザを接続', 'ホストで承認ツールを開き、下のフィンガープリントをコピーして貼り付けてください。承認後2分以内に接続してください。', '自分で開いた画面のフィンガープリントだけを承認してください。', '接続', 'ホストでもう一度フィンガープリントを承認してください。'],
  es: ['Conectar el navegador', 'Abre la herramienta de autorización en el equipo anfitrión. Copia la huella de abajo y pégala allí. Conéctate en los dos minutos siguientes a la autorización.', 'Autoriza solo la huella de una página que hayas abierto personalmente.', 'Conectar', 'Vuelve a autorizar la huella en el equipo anfitrión.'],
  fr: ['Connecter le navigateur', 'Sur l’ordinateur hôte, ouvrez l’outil d’autorisation et collez-y l’empreinte ci-dessous. Connectez-vous dans les deux minutes qui suivent l’autorisation.', 'Autorisez uniquement l’empreinte d’une page que vous avez ouverte vous-même.', 'Se connecter', 'Autorisez de nouveau l’empreinte sur l’ordinateur hôte.'],
  'zh-Hans': ['连接浏览器', '在主机上打开授权工具，将下方指纹复制并粘贴到工具中。请在授权后两分钟内连接。', '请只授权您亲自打开的页面上显示的指纹。', '连接', '请在主机上重新授权此指纹。'],
  'zh-Hant': ['連線瀏覽器', '在主機上開啟授權工具，將下方指紋複製並貼到工具中。請在授權後兩分鐘內連線。', '請只授權您親自開啟的頁面上顯示的指紋。', '連線', '請在主機上重新授權此指紋。'],
}
function locale(tag) {
  const base = tag.toLowerCase().split('-')[0]
  if (base !== 'zh') return base
  return /^zh-(hant|tw|hk|mo)(-|$)/i.test(tag) ? 'zh-Hant' : 'zh-Hans'
}
const lang = (navigator.languages || [navigator.language]).map(locale).find(l => Object.hasOwn(copy, l)) || 'en'
const [title, steps, warning, connect, retry] = copy[lang]
document.documentElement.lang = lang
document.title = document.querySelector('h1').textContent = 'Railpunch · ' + title
document.querySelector('#steps').textContent = steps
document.querySelector('#warning').textContent = warning
document.querySelector('button').textContent = connect

const hex = bytes => Array.from(bytes, x => x.toString(16).padStart(2,'0')).join('')
const proof = hex(crypto.getRandomValues(new Uint8Array(24)))
const button = document.querySelector('button')
crypto.subtle.digest('SHA-256', new TextEncoder().encode(proof)).then(buf => {
  document.querySelector('#hash').textContent = hex(new Uint8Array(buf))
  button.disabled = false
})
button.onclick = async () => {
  button.disabled = true
  try {
    const r = await fetch('/api/preview-login', {method:'POST', redirect:'error', headers:{'Content-Type':'text/plain'}, body:proof})
    if (!r.ok) throw Error()
    const {session} = await r.json()
    if (!session) throw Error()
    localStorage.setItem('rp.session',session)
    location.replace('/')
  } catch {
    document.querySelector('[role=status]').textContent = retry
    button.disabled = false
  }
}
