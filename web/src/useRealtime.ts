import { useEffect, useRef, useState } from 'react'
import type { LiveEvent } from './types'

export function useRealtime(userID: number | undefined, onEvent: (event: LiveEvent) => void) {
  const [status, setStatus] = useState<'offline' | 'connecting' | 'online'>('offline')
  const wsRef = useRef<WebSocket | null>(null)
  const handler = useRef(onEvent)
  handler.current = onEvent
  useEffect(() => {
    if (!userID) { setStatus('offline'); return }
    let stopped = false, retries = 0
    let timer: ReturnType<typeof setTimeout>
    const seen = new Set<string>()
    const connect = () => {
      if (stopped) return
      setStatus('connecting')
      const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/api/v1/ws`)
      wsRef.current = ws
      ws.onopen = () => { if (stopped) { ws.close(); return }; retries = 0; setStatus('online') }
      ws.onmessage = e => {
        try {
          const event = JSON.parse(e.data) as LiveEvent
          if (!event.id || seen.has(event.id)) return
          seen.add(event.id)
          if (seen.size > 2000) seen.delete(seen.values().next().value!)
          handler.current(event)
        } catch { /* A malformed transport frame cannot mutate application state. */ }
      }
      ws.onclose = () => { if (stopped) return; setStatus('connecting'); timer = setTimeout(connect, Math.min(15000, 500 * 2 ** retries++) + Math.random() * 250) }
      ws.onerror = () => ws.close()
    }
    connect()
    return () => { stopped = true; clearTimeout(timer); wsRef.current?.close(); wsRef.current = null }
  }, [userID])
  return { status, send: (body: unknown) => {
    if (wsRef.current?.readyState !== WebSocket.OPEN) return false
    wsRef.current.send(JSON.stringify(body)); return true
  } }
}
