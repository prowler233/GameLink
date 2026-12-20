import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Activity, ArrowDownUp, ArrowRight, Check, ChevronDown, ChevronLeft, ChevronRight, CircleHelp, Clock3, Crosshair, Crown, Gamepad2, Globe2, Layers3, LogOut, Plus, Radio, Search, Settings2, ShieldCheck, Sparkles, Swords, Target, Trophy, Users, Wifi, X, Zap } from 'lucide-react'
import { api, ApiError } from './api'
import { useRealtime } from './useRealtime'
import type { Game, LiveEvent, Rank, Room, Ticket, User } from './types'
import AuthModal from './AuthModal'
import RoomPanel from './RoomPanel'
import AdminPanel from './AdminPanel'

type View = 'lobby' | 'match' | 'rank'
const regions: Record<string, string> = { asia: '亚洲', europe: '欧洲', america: '美洲' }
function theme(game?: Game) { return game?.slug === 'league' ? 'league' : game?.slug === 'apex' ? 'apex' : 'valorant' }
function GameMark({ game, size = 30 }: { game?: Game; size?: number }) { return game?.slug === 'league' ? <Swords size={size} /> : game?.slug === 'apex' ? <Target size={size} /> : <Crosshair size={size} /> }

export default function App() {
  const [view, setView] = useState<View>('lobby')
  const [user, setUser] = useState<User | null>(null)
  const [games, setGames] = useState<Game[]>([])
  const [rooms, setRooms] = useState<Room[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [gameID, setGameID] = useState(0)
  const [matchGameID, setMatchGameID] = useState(0)
  const [region, setRegion] = useState('asia')
  const [query, setQuery] = useState('')
  const [ticket, setTicket] = useState<Ticket | null>(null)
  const [ranking, setRanking] = useState<Rank[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [busy, setBusy] = useState(false)
  const [authOpen, setAuthOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)
  const [adminOpen, setAdminOpen] = useState(false)
  const [userMenu, setUserMenu] = useState(false)
  const [selectedRoom, setSelectedRoom] = useState<string | null>(() => new URLSearchParams(location.search).get('room'))
  const [event, setEvent] = useState<LiveEvent | null>(null)
  const [notice, setNotice] = useState('')
  const [now, setNow] = useState(Date.now())
  const notify = useCallback((message: string) => setNotice(message), [])
  const matchGame = games.find(g => g.id === matchGameID) ?? games[0]

  const refreshSession = useCallback(async () => {
    try { const res = await api<{ user: User }>('/auth/me'); setUser(res.user); setTicket((await api<{ ticket: Ticket | null }>('/matchmaking/tickets/current')).ticket) }
    catch (e) { if (e instanceof ApiError && e.status === 401) { setUser(null); setTicket(null) } else throw e }
  }, [])
  const refreshRooms = useCallback(async () => {
    const res = await api<{ items: Room[]; total: number }>(`/rooms?page=${page}${gameID ? `&game_id=${gameID}` : ''}&region=${region}`)
    setRooms(res.items); setTotal(res.total)
  }, [gameID, region, page])
  const refreshGames = useCallback(async () => {
    const res = await api<{ items: Game[] }>('/games'); setGames(res.items)
  }, [])
  const refresh = useCallback(async () => { await Promise.all([refreshSession(), refreshRooms(), refreshGames()]) }, [refreshSession, refreshRooms, refreshGames])
  const live = useRealtime(user?.id, e => {
    setEvent(e)
    if (e.type === 'connected' || e.type.startsWith('matchmaking.') || e.type === 'room.updated') void refreshSession().catch(e => notify(e.message))
    if (e.type === 'matchmaking.matched') { const data = e.data as { room_id: string }; setSelectedRoom(data.room_id); notify('匹配成功！你的小队已集结。') }
  })

  useEffect(() => { let alive = true; Promise.all([refreshGames(), refreshSession()]).catch(e => alive && setLoadError(e.message)).finally(() => alive && setLoading(false)); return () => { alive = false } }, [refreshGames, refreshSession])
  useEffect(() => { void refreshRooms().then(() => setLoadError('')).catch(e => setLoadError(e.message)); const timer = setInterval(() => void refreshRooms().catch(() => {}), 8000); return () => clearInterval(timer) }, [refreshRooms])
  useEffect(() => { if (!matchGameID && games.length) setMatchGameID(games[0].id) }, [games, matchGameID])
  useEffect(() => { if (!user) return; const timer = setInterval(() => void refreshSession().catch(e => notify(e.message)), ticket?.status === 'queued' ? 2000 : 8000); return () => clearInterval(timer) }, [user?.id, ticket?.status, refreshSession, notify])
  useEffect(() => { if (view !== 'rank' || !matchGame) return; const load = () => api<{ items: Rank[] }>(`/leaderboards/${matchGame.id}`).then(res => setRanking(res.items)).catch(e => notify(e.message)); void load(); const timer = setInterval(load, 8000); return () => clearInterval(timer) }, [view, matchGame?.id, notify])
  useEffect(() => { if (ticket?.status !== 'queued') return; const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer) }, [ticket?.status])
  useEffect(() => { if (!notice) return; const timer = setTimeout(() => setNotice(''), 5000); return () => clearTimeout(timer) }, [notice])
  useEffect(() => { if (ticket?.status === 'matched' && ticket.room_id && user?.current_room_id === ticket.room_id) setSelectedRoom(ticket.room_id) }, [ticket?.id, ticket?.status, user?.current_room_id])

  const waited = ticket ? Math.max(0, Math.floor((now - Date.parse(ticket.created_at)) / 1000)) : 0
  const filtered = rooms.filter(r => !query || r.name.toLowerCase().includes(query.toLowerCase()) || r.game.name.toLowerCase().includes(query.toLowerCase()))
  const queued = ticket?.status === 'queued'
  function requireUser(action: () => void) { if (!user) setAuthOpen(true); else action() }
  async function join(room: Room) {
    if (!user) { setAuthOpen(true); return }
    if (user.current_room_id === room.id) { setSelectedRoom(room.id); return }
    setBusy(true)
    try { await api(`/rooms/${room.id}/join`, 'POST'); setSelectedRoom(room.id); await refresh() }
    catch (e) { notify((e as Error).message) } finally { setBusy(false) }
  }
  async function enqueue() {
    if (!user) { setAuthOpen(true); return }
    if (!matchGame) return
    setBusy(true)
    try { const t = await api<Ticket>('/matchmaking/tickets', 'POST', { game_id: matchGame.id, region }); setTicket(t); setNow(Date.now()); await refreshSession() }
    catch (e) { notify((e as Error).message) } finally { setBusy(false) }
  }
  async function cancel() {
    if (!ticket) return; setBusy(true)
    try { await api(`/matchmaking/tickets/${ticket.id}`, 'DELETE'); await refreshSession(); notify('已退出匹配队列') }
    catch (e) { notify((e as Error).message); await refreshSession().catch(() => {}) } finally { setBusy(false) }
  }
  async function logout() {
    try { await api('/auth/logout', 'POST'); setUser(null); setTicket(null); setUserMenu(false); setSelectedRoom(null) }
    catch (e) { notify((e as Error).message) }
  }
  async function create(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); const form = new FormData(e.currentTarget); setBusy(true)
    try {
      const room = await api<Room>('/rooms', 'POST', { game_id: Number(form.get('game_id')), name: form.get('name'), region: form.get('region'), capacity: Number(form.get('capacity')) })
      setSelectedRoom(room.id); setCreateOpen(false); await refresh()
    } catch (e) { notify((e as Error).message) } finally { setBusy(false) }
  }

  return <div className="app-shell">
    <aside className="sidebar">
      <a className="brand" href="/" aria-label="GameLink 首页"><div className="brand-icon"><Gamepad2 size={23} /></div><span>Game<span className="brand-light">Link</span><b>●</b></span></a>
      <span className="sidebar-label">PLAY TOGETHER</span>
      <nav aria-label="主导航">{([{ id: 'lobby', text: '组队大厅', icon: <Layers3 size={19} /> }, { id: 'match', text: '智能匹配', icon: <Zap size={19} /> }, { id: 'rank', text: '积分排行榜', icon: <Trophy size={19} /> }] as const).map(item => <button key={item.id} className={`nav-item ${view === item.id ? 'active' : ''}`} onClick={() => setView(item.id)}>{item.icon}<span>{item.text}</span>{view === item.id && <ChevronRight size={15} />}{item.id === 'match' && queued && <i className="online-dot" />}</button>)}</nav>
      <div className="sidebar-divider" /><span className="sidebar-label">YOUR GAMES</span>
      <div className="sidebar-games">{games.map(g => <button className="sidebar-game" key={g.id} onClick={() => { setGameID(g.id); setMatchGameID(g.id); setPage(1); setView('lobby') }}><span className={`mini-game ${theme(g)}`}><GameMark game={g} size={17} /></span>{g.name}</button>)}</div>
      <div className="sidebar-bottom"><div className="squad-note"><div className="squad-note-icon"><Users size={22} /><Sparkles size={12} /></div><strong>好队友，让游戏更好玩。</strong><p>每一次连接，都是默契的开始。</p><button className="text-button" onClick={() => setView('match')}>寻找我的小队<ArrowRight size={14} /></button></div><a className="help-link" href="https://github.com/heroiclabs/nakama" target="_blank" rel="noreferrer"><CircleHelp size={16} />开源灵感 · Nakama<ArrowRight size={13} /></a><div className="sidebar-footer">GAMELINK <span>一起，打得更好。</span></div></div>
    </aside>

    <div className="main-shell"><header className="topbar"><div className="breadcrumb">探索 <ChevronRight size={14} /><strong>{view === 'lobby' ? '组队大厅' : view === 'match' ? '智能匹配' : '积分排行榜'}</strong></div><div className="topbar-actions"><span className={`connection ${live.status}`}><i />{live.status === 'online' ? '实时连接正常' : live.status === 'connecting' ? '正在连接…' : '发现你的下一位队友'}</span><div className="topbar-divider" />{user ? <div className="user-wrap"><button className="user-button" onClick={() => setUserMenu(!userMenu)}><span className={`avatar tiny tone-${user.id % 5}`}>{user.username.slice(0, 1).toUpperCase()}</span>{user.username}<ChevronDown size={14} /></button>{userMenu && <div className="user-menu">{user.role === 'admin' && <button onClick={() => { setAdminOpen(true); setUserMenu(false) }}><Settings2 size={16} />游戏管理</button>}<button onClick={logout}><LogOut size={16} />退出登录</button></div>}</div> : <button className="button primary small" onClick={() => setAuthOpen(true)}>登录 / 注册<ArrowRight size={15} /></button>}</div></header>

      <main>
        {loadError && <div className="error-banner" role="alert"><Wifi size={18} />{loadError}<button className="text-button" onClick={() => refresh().then(() => setLoadError('')).catch(e => setLoadError(e.message))}>重新连接</button></div>}
        {user?.current_room_id && <button className="active-room-banner" onClick={() => setSelectedRoom(user.current_room_id)}><Radio size={18} /><span>你的小队正在等你</span><strong>返回当前房间<ArrowRight size={16} /></strong></button>}
        {queued && view !== 'match' && <button className="active-room-banner matching-banner" onClick={() => setView('match')}><Activity size={18} /><span>正在寻找合适的队友…</span><strong>查看匹配进度<ArrowRight size={16} /></strong></button>}

        {view === 'lobby' && <>
          <div className="page-heading"><div><div className="eyebrow"><span className="lime-line" />THE LOBBY</div><h1>组队大厅<span className="heading-dot">.</span></h1><p>找到同频的队友，让每一局都值得。</p></div><button className="button secondary" disabled={!games.length} onClick={() => requireUser(() => setCreateOpen(true))}><Plus size={18} />创建房间</button></div>
          <section className="hero"><div className="hero-grid" /><div className="hero-content"><span className="hero-badge"><Zap size={13} />更好的游戏，从连接开始</span><h2>一个人很强。<br /><span>一起，无限可能。</span></h2><p>无论你热爱哪款游戏，总有人和你一样。<br />让智能匹配帮你找到下一位默契队友。</p><button className="button primary" onClick={() => setView('match')}>开启智能匹配<ArrowRight size={18} /></button><div className="hero-footnote"><ShieldCheck size={14} />同游戏 · 同地区 · 实力相近</div></div><div className="hero-art" aria-hidden="true"><div className="orbital orbital-one" /><div className="orbital orbital-two" /><div className="art-cross cross-one" /><div className="art-cross cross-two" /><div className="art-card card-back"><Swords size={46} /></div><div className="art-card card-front"><Gamepad2 size={82} strokeWidth={1.4} /><div className="art-card-bottom"><span>PLAYER CONNECTED</span><i /></div></div><div className="floating-pill"><span className="online-dot" /><span>找到属于你的小队</span><Check size={14} /></div><div className="art-coordinate">GL / SQUAD NETWORK<br />EST. 2026</div></div></section>
          <div className="section-heading"><h2>选择你的主场<span>CHOOSE YOUR GAME</span></h2><span className="subtle-link">{games.length} 款游戏，更多默契</span></div>
          <div className="game-cards">{loading && !games.length ? <div className="skeleton" /> : games.map(g => <button key={g.id} className={`game-card ${theme(g)} ${gameID === g.id ? 'chosen' : ''}`} onClick={() => { setGameID(gameID === g.id ? 0 : g.id); setMatchGameID(g.id); setPage(1) }}><div className="game-card-pattern" /><span className="game-genre">{g.genre}</span><div className="game-symbol"><GameMark game={g} size={58} /></div><div className="game-card-bottom"><div><strong>{g.name}</strong><span>{g.match_size} 人默契小队</span></div><span className="game-arrow">{gameID === g.id ? <Check size={18} /> : <ArrowRight size={18} />}</span></div></button>)}</div>
          {!loading && !games.length && <div className="empty-state"><Gamepad2 /><h3>游戏正在准备中</h3><p>请管理员添加并启用游戏。</p></div>}
          <section className="lobby-section"><div className="section-heading"><h2>发现小队<span className="count-badge">{total}</span></h2><span className="live-label"><i className="online-dot" />实时更新</span></div><div className="lobby-toolbar"><div className="filter-chips"><button className={`chip ${gameID === 0 ? 'selected' : ''}`} onClick={() => { setGameID(0); setPage(1) }}>全部游戏</button>{games.map(g => <button key={g.id} className={`chip ${gameID === g.id ? 'selected' : ''}`} onClick={() => { setGameID(g.id); setPage(1) }}>{g.name}</button>)}</div><div className="toolbar-bottom"><div className="search-input"><Search size={17} /><input aria-label="搜索房间" placeholder="搜索房间或游戏…" value={query} onChange={e => setQuery(e.target.value)} /></div><div className="region-select"><Globe2 size={15} /><select aria-label="服务器地区" value={region} onChange={e => { setRegion(e.target.value); setPage(1) }}>{Object.entries(regions).map(([id, name]) => <option value={id} key={id}>{name}服务器</option>)}</select></div><span className="sort-label"><ArrowDownUp size={14} />最新创建</span></div></div>
            <div className="room-grid">{filtered.map(room => <article className="room-card" key={room.id}><div className="room-card-top"><span className={`mini-game ${theme(room.game)}`}><GameMark game={room.game} size={19} /></span><span>{room.game.name}</span><span className="status open"><i />{room.members.length >= room.capacity ? '已满员' : '招募中'}</span></div><button className="room-title" onClick={() => setSelectedRoom(room.id)}>{room.name}</button><div className="room-tags"><span><Globe2 size={12} />{regions[room.region]}</span><span>{room.source === 'matchmaking' ? '智能组队' : '自由组队'}</span><span>{room.capacity} 人小队</span></div><div className="room-card-footer"><div className="avatar-stack">{room.members.slice(0, 4).map(m => <span title={m.username} className={`avatar tiny tone-${m.user_id % 5}`} key={m.user_id}>{m.username.slice(0, 1).toUpperCase()}</span>)}{room.members.length < room.capacity && <span className="avatar tiny empty"><Plus size={12} /></span>}<span className="member-count">{room.members.length}<span>/{room.capacity}</span></span></div><button className="join-button" disabled={busy || room.members.length >= room.capacity && user?.current_room_id !== room.id} onClick={() => join(room)}>{user?.current_room_id === room.id ? '返回房间' : '加入房间'}<ArrowRight size={14} /></button></div></article>)}</div>
            {!filtered.length && <div className="empty-state"><Users size={33} /><h3>{query ? '没有找到这个小队' : '下一支小队，由你发起。'}</h3><p>{query ? '试试其他房间名称，或切换游戏和地区。' : '创建一个房间，或让智能匹配为你寻找队友。'}</p><button className="button secondary small" disabled={!games.length} onClick={() => requireUser(() => setCreateOpen(true))}><Plus size={15} />创建房间</button></div>}
            {total > 24 && <div className="pagination"><button className="icon-button" aria-label="上一页" disabled={page === 1} onClick={() => setPage(page - 1)}><ChevronLeft /></button><span>{page} / {Math.ceil(total / 24)}</span><button className="icon-button" aria-label="下一页" disabled={page * 24 >= total} onClick={() => setPage(page + 1)}><ChevronRight /></button></div>}
          </section>
        </>}

        {view === 'match' && <><div className="page-heading"><div><div className="eyebrow"><span className="lime-line" />FIND YOUR SQUAD</div><h1>智能匹配<span className="heading-dot">.</span></h1><p>把寻找队友的时间，留给游戏。</p></div><span className="tag accent"><ShieldCheck size={14} />实力匹配 · 公平组队</span></div><div className="match-layout"><section className="surface match-settings"><span className="eyebrow">01 / 选择你的主场</span><h2>这一局，玩什么？</h2><div className="match-game-list">{games.map(g => <button className={`match-game ${matchGame?.id === g.id ? 'selected' : ''}`} key={g.id} disabled={queued} onClick={() => setMatchGameID(g.id)}><span className={`mini-game ${theme(g)}`}><GameMark game={g} size={24} /></span><span><strong>{g.name}</strong><small>{g.genre} · {g.match_size} 人小队</small></span><span className="radio-circle">{matchGame?.id === g.id && <i />}</span></button>)}</div><label>服务器地区<select value={region} disabled={queued} onChange={e => setRegion(e.target.value)}>{Object.entries(regions).map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select></label><p className="info-box"><Globe2 size={17} />我们会为你寻找同一地区、实力相近的队友。</p></section><section className={`surface match-stage ${queued ? 'searching' : ''}`}><div className="radar"><div className="radar-ring r1" /><div className="radar-ring r2" /><div className="radar-ring r3" />{queued && <div className="radar-sweep" />}<div className="radar-center"><Zap size={34} /></div><i className="radar-dot d1" /><i className="radar-dot d2" /></div><span className="eyebrow">{queued ? 'SEARCHING FOR YOUR TEAM' : 'BETTER TOGETHER'}</span><h2>{queued ? '正在连接同频队友…' : '你的下一位队友，就在这里。'}</h2><p className="muted">{queued ? `${games.find(g => g.id === ticket.game_id)?.name ?? '游戏'} · ${regions[ticket.region]} · 实力范围随等待时间逐步扩大` : '选择游戏，点击开始，剩下的交给我们。'}</p>{queued ? <><div className="match-clock"><Clock3 size={21} />{String(Math.floor(waited / 60)).padStart(2, '0')}<span>:</span>{String(waited % 60).padStart(2, '0')}</div><button className="button secondary" disabled={busy} onClick={cancel}>取消匹配<X size={16} /></button><p className="match-limit">匹配最长等待 5 分钟，成功后将自动创建房间。</p></> : <><button className="button primary" disabled={busy || !matchGame || !!user?.current_room_id} onClick={enqueue}><Zap size={18} />{busy ? '加入队列中…' : '开始匹配'}<ArrowRight size={18} /></button>{user?.current_room_id && <button className="text-button" onClick={() => setSelectedRoom(user.current_room_id)}>先返回当前房间</button>}{ticket?.status === 'expired' && <p className="form-error">上一次匹配已超时，可以重新开始。</p>}</>}<div className="match-principles"><span><Check size={14} />同地区优先</span><span><Check size={14} />实力相近</span><span><Check size={14} />避免重复组队</span></div></section></div></>}

        {view === 'rank' && <><div className="page-heading"><div><div className="eyebrow"><span className="lime-line" />THE LEADERBOARD</div><h1>每一份默契，都有回响<span className="heading-dot">.</span></h1><p>参与对局，积累积分。下一次登顶，由你定义。</p></div><Trophy className="heading-trophy" size={48} /></div><div className="rank-game-tabs">{games.map(g => <button key={g.id} className={`chip ${matchGame?.id === g.id ? 'selected' : ''}`} onClick={() => setMatchGameID(g.id)}><GameMark game={g} size={16} />{g.name}</button>)}</div><div className="rank-podium">{ranking.slice(0, 3).map((r, i) => <article className={`podium p${i}`} key={r.user_id}><span className="podium-number">0{i + 1}</span>{i === 0 && <Crown className="podium-crown" size={28} />}<div className={`avatar big tone-${r.user_id % 5}`}>{r.username.slice(0, 1).toUpperCase()}</div><h3>{r.username}</h3><strong>{r.score.toLocaleString()}<small>积分</small></strong><span>{r.wins} 胜 / {r.played} 场</span></article>)}</div><section className="surface rank-table"><div className="section-heading"><h2>全服积分榜<span className="tag">{matchGame?.name}</span></h2><span className="muted">胜利 +25 · 参与 +5</span></div><div className="table-scroll"><table><thead><tr><th>排名</th><th>玩家</th><th>胜场</th><th>参与对局</th><th>积分</th></tr></thead><tbody>{ranking.map(r => <tr className={r.user_id === user?.id ? 'my-rank' : ''} key={r.user_id}><td><span className={`rank-number rank-${r.rank}`}>{String(r.rank).padStart(2, '0')}</span></td><td><div className="table-user"><span className={`avatar tiny tone-${r.user_id % 5}`}>{r.username.slice(0, 1).toUpperCase()}</span>{r.username}{r.user_id === user?.id && <span className="tag accent">你</span>}</div></td><td>{r.wins}</td><td>{r.played}</td><td className="score">{r.score.toLocaleString()}</td></tr>)}</tbody></table></div>{!ranking.length && <div className="empty-state"><Trophy size={34} /><h3>第一份荣耀，等待你来书写。</h3><p>对局结果由管理员核验，结算后即可登上排行榜。</p><button className="button secondary" onClick={() => setView('match')}>寻找我的小队<ArrowRight size={15} /></button></div>}</section></>}

        <footer className="page-footer"><span><Gamepad2 size={15} />连接玩家，连接热爱。</span><div><span>为每一位热爱游戏的你</span><span className="footer-dot">●</span><span>GameLink</span></div></footer>
      </main>
    </div>
    {notice && <div className="toast" role="status"><Activity size={18} /><span>{notice}</span><button className="icon-button" aria-label="关闭提示" onClick={() => setNotice('')}><X size={15} /></button></div>}
    {authOpen && <AuthModal onClose={() => setAuthOpen(false)} onSuccess={u => { setUser(u); setAuthOpen(false); notify('连接成功，欢迎加入 GameLink'); void refreshSession() }} />}
    {selectedRoom && <RoomPanel key={`${selectedRoom}:${user?.id}`} id={selectedRoom} user={user} event={event} send={live.send} onClose={() => { setSelectedRoom(null); history.replaceState({}, '', location.pathname) }} onRefresh={refresh} onLogin={() => setAuthOpen(true)} onError={notify} />}
    {adminOpen && <AdminPanel onClose={() => setAdminOpen(false)} onRefresh={refreshGames} onError={notify} />}
    {createOpen && <div className="overlay"><section className="modal" role="dialog" aria-modal="true" aria-label="创建房间"><button className="icon-button close" aria-label="取消创建" onClick={() => setCreateOpen(false)}><X /></button><span className="eyebrow">BUILD YOUR SQUAD</span><h2>发起一场默契。</h2><p className="muted">为你的小队起个名字，邀请队友一起出发。</p><form onSubmit={create}><label>房间名称<input name="name" autoFocus required minLength={2} maxLength={80} placeholder="例如：轻松上分，快乐组队" /></label><label>游戏<select name="game_id" defaultValue={gameID || games[0]?.id}>{games.map(g => <option key={g.id} value={g.id}>{g.name}</option>)}</select></label><div className="form-grid"><label>服务器地区<select name="region" defaultValue={region}>{Object.entries(regions).map(([id, name]) => <option key={id} value={id}>{name}</option>)}</select></label><label>小队人数<input type="number" name="capacity" min={2} max={10} required defaultValue={games.find(g => g.id === gameID)?.match_size ?? 5} /></label></div><button className="button primary wide" disabled={busy}>创建我的小队<ArrowRight size={17} /></button></form></section></div>}
  </div>
}
