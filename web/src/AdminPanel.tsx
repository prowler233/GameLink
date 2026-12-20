import { useEffect, useState, type FormEvent } from 'react'
import { Plus, Save, X } from 'lucide-react'
import { api } from './api'
import type { Game } from './types'

const blank = { id: 0, slug: '', name: '', genre: '', description: '', match_size: 3, enabled: true }
export default function AdminPanel({ onClose, onRefresh, onError }: { onClose: () => void; onRefresh: () => Promise<void>; onError: (message: string) => void }) {
  const [games, setGames] = useState<Game[]>([])
  const [edit, setEdit] = useState<Game>(blank)
  const [busy, setBusy] = useState(false)
  async function load() { try { setGames((await api<{ items: Game[] }>('/admin/games')).items) } catch (e) { onError((e as Error).message) } }
  useEffect(() => { void load() }, [])
  async function submit(e: FormEvent) {
    e.preventDefault(); setBusy(true)
    try { await api(`/admin/games${edit.id ? `/${edit.id}` : ''}`, edit.id ? 'PUT' : 'POST', edit); await Promise.all([load(), onRefresh()]); onError('游戏配置已保存') }
    catch (e) { onError((e as Error).message) } finally { setBusy(false) }
  }
  return <div className="overlay"><section className="modal admin-modal" role="dialog" aria-modal="true" aria-label="游戏管理">
    <button className="icon-button close" aria-label="关闭游戏管理" onClick={onClose}><X /></button><span className="eyebrow">CONTROL ROOM</span><h2>游戏管理</h2><p className="muted">维护游戏与队伍人数，停用后不再接受新的组队和匹配。</p>
    <div className="admin-game-tabs">{games.map(g => <button key={g.id} className={`chip ${edit.id === g.id ? 'selected' : ''}`} onClick={() => setEdit(g)}>{g.name}{!g.enabled && ' · 已停用'}</button>)}<button className="chip" onClick={() => setEdit(blank)}><Plus size={14} />新增游戏</button></div>
    <form onSubmit={submit}><div className="form-grid"><label>游戏名称<input required minLength={2} maxLength={80} value={edit.name} onChange={e => setEdit({ ...edit, name: e.target.value })} /></label><label>唯一标识<input required pattern="[a-z0-9-]{2,40}" value={edit.slug} onChange={e => setEdit({ ...edit, slug: e.target.value })} placeholder="小写字母、数字、短横线" /></label><label>游戏分类<input required maxLength={40} value={edit.genre} onChange={e => setEdit({ ...edit, genre: e.target.value })} /></label><label>匹配人数<input type="number" min={2} max={10} required value={edit.match_size} onChange={e => setEdit({ ...edit, match_size: Number(e.target.value) })} /></label></div><label>游戏介绍<textarea maxLength={500} value={edit.description} onChange={e => setEdit({ ...edit, description: e.target.value })} /></label><label className="check-label"><input type="checkbox" checked={edit.enabled} onChange={e => setEdit({ ...edit, enabled: e.target.checked })} />接受组队与匹配</label><button className="button primary" disabled={busy}><Save size={17} />{busy ? '保存中…' : '保存配置'}</button></form>
  </section></div>
}
