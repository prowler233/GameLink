import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Check, ChevronRight, Copy, Crown, LogOut, MessageSquare, Send, ShieldCheck, UserPlus, Users, X } from 'lucide-react'
import { api, mergeMessages } from './api'
import type { LiveEvent, Message, PendingMessage, Room, User } from './types'

const regions: Record<string, string> = { asia: '亚洲', europe: '欧洲', america: '美洲' }
const statuses: Record<string, string> = { open: '等待队友', in_progress: '游戏进行中', completed: '对局已结算', closed: '房间已关闭' }

export default function RoomPanel({ id, user, event, send, onClose, onRefresh, onLogin, onError }: {
  id: string; user: User | null; event: LiveEvent | null; send: (body: unknown) => boolean
  onClose: () => void; onRefresh: () => Promise<void>; onLogin: () => void; onError: (message: string) => void
}) {
  const [room, setRoom] = useState<Room | null>(null)
  const [messages, setMessages] = useState<Message[]>([])
  const storageKey = `gamelink:pending:${user?.id ?? 0}:${id}`
  const [pending, setPending] = useState<PendingMessage[]>(() => {
    try { const saved = JSON.parse(sessionStorage.getItem(storageKey) ?? '[]') as PendingMessage[]; return saved.filter(p => p.room_id === id && typeof p.content === 'string').map(p => ({ ...p, state: 'failed' })) }
    catch { return [] }
  })
  const [content, setContent] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [winners, setWinners] = useState<number[]>([])
  const [confirm, setConfirm] = useState<'close' | 'results' | null>(null)
  const end = useRef<HTMLDivElement>(null)
  const cursor = useRef(0)
  const loadingHistory = useRef(false)
  const isMember = !!room?.members.some(m => m.user_id === user?.id)
  const active = room?.status === 'open' || room?.status === 'in_progress'
  const mine = room?.members.find(m => m.user_id === user?.id)
  const owner = room?.owner_id === user?.id

  const loadRoom = useCallback(async () => {
    try { setRoom(await api<Room>(`/rooms/${id}`)); setError('') }
    catch (e) { setError((e as Error).message) }
  }, [id])

  const loadHistory = useCallback(async () => {
    if (!user || loadingHistory.current) return
    loadingHistory.current = true
    try {
      let more = true
      while (more) {
        const page = await api<{ items: Message[]; has_more: boolean }>(`/rooms/${id}/messages?limit=100${cursor.current ? `&after_id=${cursor.current}` : ''}`)
        const initial = cursor.current === 0
        if (page.items.length) {
          cursor.current = Math.max(cursor.current, ...page.items.map(m => m.id))
          setMessages(prev => mergeMessages(prev, page.items))
          setPending(prev => prev.filter(p => !page.items.some(m => m.client_id === p.client_id && m.user_id === user.id)))
        }
        more = !initial && page.has_more
      }
    } catch (e) { if (isMember) onError((e as Error).message) }
    finally { loadingHistory.current = false }
  }, [id, user?.id, isMember, onError])

  useEffect(() => { void loadRoom(); const timer = setInterval(loadRoom, 4000); return () => clearInterval(timer) }, [loadRoom])
  useEffect(() => { try { sessionStorage.setItem(storageKey, JSON.stringify(pending)) } catch { /* In-memory retries still work when storage is full. */ } }, [storageKey, pending])
  useEffect(() => { if (!isMember) return; void loadHistory(); const timer = setInterval(loadHistory, 3000); return () => clearInterval(timer) }, [isMember, loadHistory])
  useEffect(() => {
    if (!event) return
    if (event.type === 'message.created' || event.type === 'chat.ack') {
      const msg = event.data as Message
      if (msg.room_id !== id || !isMember) return
      // History owns the cursor: an out-of-order live frame must not skip a gap.
      setMessages(prev => mergeMessages(prev, [msg]))
      if (msg.user_id === user?.id) setPending(prev => prev.filter(p => p.client_id !== msg.client_id))
      void loadHistory()
    } else if (event.type === 'error') {
      const data = event.data as { client_id?: string; message: string }
      setPending(prev => prev.map(p => p.client_id === data.client_id ? { ...p, state: 'failed' } : p)); onError(data.message)
    } else if (event.type === 'room.updated') { void loadRoom() }
  }, [event, id, isMember, user?.id, loadHistory, loadRoom, onError])
  useEffect(() => { end.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }) }, [messages.length, pending.length])
  useEffect(() => { const timer = setInterval(() => setPending(prev => prev.map(p => p.state === 'sending' ? { ...p, state: 'failed' } : p)), 8000); return () => clearInterval(timer) }, [])

  async function action(path: string, method = 'POST', body?: unknown) {
    setBusy(true)
    try { await api(`/rooms/${id}${path}`, method, body); await Promise.all([loadRoom(), onRefresh()]) }
    catch (e) { onError((e as Error).message) } finally { setBusy(false); setConfirm(null) }
  }
  async function deliver(p: PendingMessage) {
    setPending(prev => prev.map(item => item.client_id === p.client_id ? { ...item, state: 'sending' } : item))
    if (send({ type: 'chat.send', ...p })) return
    try {
      const msg = await api<Message>(`/rooms/${id}/messages`, 'POST', { client_id: p.client_id, content: p.content })
      setMessages(prev => mergeMessages(prev, [msg])); setPending(prev => prev.filter(item => item.client_id !== p.client_id))
    } catch (e) { setPending(prev => prev.map(item => item.client_id === p.client_id ? { ...item, state: 'failed' } : item)); onError((e as Error).message) }
  }
  function submit(e: FormEvent) {
    e.preventDefault(); if (!content.trim() || !isMember) return
    const p: PendingMessage = { client_id: crypto.randomUUID(), room_id: id, content: content.trim(), state: 'sending' }
    setPending(prev => [...prev, p]); setContent(''); void deliver(p)
  }
  async function copy() { try { await navigator.clipboard.writeText(`${location.origin}/?room=${id}`); onError('房间链接已复制') } catch { onError('复制失败，可复制浏览器中的房间链接') } }

  return <div className="overlay room-overlay" onMouseDown={e => e.target === e.currentTarget && onClose()}>
    <section className="room-panel" role="dialog" aria-modal="true" aria-label="组队房间">
      <header className="panel-header"><div><span className="eyebrow">YOUR SQUAD</span><h2>{room?.name ?? '正在载入房间…'}</h2></div><button className="icon-button" aria-label="关闭房间面板" onClick={onClose}><X /></button></header>
      {error && <div className="form-error" role="alert">{error}<button className="text-button" onClick={loadRoom}>重新加载</button></div>}
      {room && <>
        <div className="room-meta"><span className="tag accent">{room.game.name}</span><span>{regions[room.region]}</span><span className={`status ${room.status}`}><i />{statuses[room.status]}</span><button className="icon-button" aria-label="复制房间链接" onClick={copy}><Copy size={16} /></button></div>
        <div className="room-body"><section className="roster-section"><div className="section-heading compact"><h3><Users size={17} />小队成员</h3><span>{room.members.length} / {room.capacity}</span></div>
          <div className="roster">{room.members.map(m => <div className="roster-member" key={m.user_id}>
            <div className={`avatar tone-${m.user_id % 5}`}>{m.username.slice(0, 1).toUpperCase()}<i className={m.online ? 'online-dot' : 'offline-dot'} /></div>
            <div className="member-name"><strong>{m.username} {m.user_id === user?.id && <small>你</small>}</strong><span>{m.user_id === room.owner_id ? <><Crown size={12} /> 房主</> : m.online ? '在线' : '离线'}</span></div>
            {room.status === 'open' && <span className={`ready-tag ${m.ready ? 'yes' : ''}`}>{m.ready ? <><Check size={13} />已准备</> : '未准备'}</span>}
            {owner && room.status === 'open' && m.user_id !== user?.id && <button className="icon-button" aria-label={`移除 ${m.username}`} disabled={busy} onClick={() => action(`/members/${m.user_id}`, 'DELETE')}><X size={14} /></button>}
          </div>)}
          {Array.from({ length: Math.max(0, room.capacity - room.members.length) }, (_, i) => <div className="roster-member empty-slot" key={`empty${i}`}><div className="avatar empty"><UserPlus size={18} /></div><span>等待下一位队友</span></div>)}</div>
          <div className="room-actions">
            {!isMember && room.status === 'open' && <button className="button primary wide" disabled={busy} onClick={() => user ? action('/join') : onLogin()}>加入小队<ChevronRight size={17} /></button>}
            {isMember && room.status === 'open' && <>
              <button className={`button ${mine?.ready ? 'secondary' : 'primary'} wide`} disabled={busy} onClick={() => action('/ready', 'PUT', { ready: !mine?.ready })}>{mine?.ready ? '取消准备' : '我准备好了'}<Check size={17} /></button>
              {owner && <button className="button secondary wide" disabled={busy || room.members.length < 2 || room.members.some(m => !m.ready)} onClick={() => action('/start')}>开始对局<ChevronRight size={17} /></button>}
              <div className="split-actions"><button className="text-button muted" disabled={busy} onClick={() => action('/leave')}><LogOut size={14} />离开房间</button>{owner && <button className="text-button danger" onClick={() => setConfirm('close')}>关闭房间</button>}</div>
            </>}
            {room.status === 'in_progress' && <p className="info-box"><ShieldCheck size={18} />对局进行中。结果由管理员核验后结算。</p>}
            {user?.role === 'admin' && room.status === 'in_progress' && <div className="admin-results"><h4>管理员 · 核验结果</h4><p className="muted">选择获胜玩家，每位胜者 +25 分，其余 +5 分。</p>{room.members.map(m => <label className="check-label" key={m.user_id}><input type="checkbox" checked={winners.includes(m.user_id)} onChange={e => setWinners(prev => e.target.checked ? [...prev, m.user_id] : prev.filter(id => id !== m.user_id))} />{m.username}</label>)}<button className="button primary wide" disabled={busy || !winners.length} onClick={() => setConfirm('results')}>提交结果</button></div>}
            {confirm && <div className="confirm-box"><p>{confirm === 'close' ? '关闭后所有成员将离开此房间。' : '核验后将记入积分，结果不能重复提交。'}</p><button className="button secondary" onClick={() => setConfirm(null)}>取消</button><button className="button primary" disabled={busy} onClick={() => confirm === 'close' ? action('/close') : (async () => { setBusy(true); try { await api(`/admin/rooms/${id}/results`, 'POST', { winner_ids: winners }); await loadRoom(); await onRefresh() } catch (e) { onError((e as Error).message) } finally { setBusy(false); setConfirm(null) } })()}>确认{confirm === 'close' ? '关闭' : '结算'}</button></div>}
          </div>
        </section>
        <section className="chat-section"><div className="section-heading compact"><h3><MessageSquare size={17} />小队频道</h3><span className="tag">文字聊天</span></div>
          <div className="chat-messages" aria-live="polite">{!isMember ? <div className="empty-state small"><MessageSquare size={28} /><p>加入小队，开启聊天。</p></div> : messages.length === 0 && pending.length === 0 ? <div className="empty-state small"><MessageSquare size={28} /><p>说声你好，默契从交流开始。</p></div> : null}
            {isMember && messages.map(m => <div className={`chat-message ${m.user_id === user?.id ? 'self' : ''}`} key={m.id}><div className="message-meta"><strong>{m.username}</strong><time>{new Date(m.created_at).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })}</time></div><p>{m.content}</p></div>)}
            {isMember && pending.map(p => <div className="chat-message self pending" key={p.client_id}><p>{p.content}</p><button className="text-button muted" disabled={p.state === 'sending'} onClick={() => deliver(p)}>{p.state === 'sending' ? '待确认…' : '未确认 · 点击重试'}</button></div>)}<div ref={end} />
          </div>
          <form className="chat-form" onSubmit={submit}><input aria-label="聊天消息" value={content} onChange={e => setContent(e.target.value)} maxLength={1000} disabled={!isMember || !active} placeholder={active ? '和队友聊聊战术…' : '此房间聊天已结束'} /><button className="icon-button send-button" aria-label="发送消息" disabled={!isMember || !active || !content.trim()}><Send size={18} /></button></form>
        </section></div>
      </>}
    </section>
  </div>
}
