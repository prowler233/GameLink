import { useState, type FormEvent } from 'react'
import { ArrowRight, Gamepad2, X } from 'lucide-react'
import { api } from './api'
import type { User } from './types'

export default function AuthModal({ onClose, onSuccess }: { onClose: () => void; onSuccess: (user: User) => void }) {
  const [register, setRegister] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); setBusy(true); setError('')
    const form = new FormData(e.currentTarget)
    const data = { email: form.get('email'), password: form.get('password'), ...(register ? { username: form.get('username') } : {}) }
    try { const res = await api<{ user: User }>(`/auth/${register ? 'register' : 'login'}`, 'POST', data); onSuccess(res.user) }
    catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  return <div className="overlay" onMouseDown={e => e.target === e.currentTarget && onClose()}>
    <section className="modal auth-modal" role="dialog" aria-modal="true" aria-label={register ? '注册账号' : '登录账号'}>
      <button className="icon-button close" aria-label="关闭" onClick={onClose}><X size={20} /></button>
      <div className="brand-icon large"><Gamepad2 /></div>
      <span className="eyebrow">YOUR NEXT TEAM STARTS HERE</span>
      <h2>{register ? '好队友，从这里开始。' : '欢迎回来，玩家。'}</h2>
      <p className="muted">{register ? '创建账号，找到与你同频的队友。' : '登录 GameLink，继续你的组队旅程。'}</p>
      <form onSubmit={submit}>
        {register && <label>玩家名称<input autoComplete="username" name="username" required minLength={3} maxLength={24} pattern="[a-zA-Z0-9_]+" placeholder="3–24 位字母、数字或下划线" /></label>}
        <label>邮箱地址<input autoFocus type="email" autoComplete="email" name="email" required maxLength={254} placeholder="player@example.com" /></label>
        <label>密码<input type="password" autoComplete={register ? 'new-password' : 'current-password'} name="password" required minLength={register ? 10 : 1} maxLength={72} placeholder={register ? '至少 10 位字符' : '输入你的密码'} /></label>
        {error && <p className="form-error" role="alert">{error}</p>}
        <button className="button primary wide" disabled={busy}>{busy ? '正在连接…' : register ? '创建账号' : '进入 GameLink'}<ArrowRight size={18} /></button>
      </form>
      <p className="auth-switch">{register ? '已经有账号？' : '还没有账号？'}<button className="text-button" onClick={() => { setRegister(!register); setError('') }}>{register ? '立即登录' : '免费注册'}</button></p>
    </section>
  </div>
}
