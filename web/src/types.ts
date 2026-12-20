export interface User { id: number; username: string; role: 'user' | 'admin'; current_room_id: string | null; active_ticket_id: string | null }
export interface Game { id: number; slug: string; name: string; genre: string; description: string; match_size: number; enabled: boolean }
export interface Member { room_id: string; user_id: number; username: string; ready: boolean; online: boolean; joined_at: string }
export interface Room { id: string; game_id: number; owner_id: number; name: string; region: string; capacity: number; status: 'open' | 'in_progress' | 'completed' | 'closed'; source: string; created_at: string; game: Game; members: Member[] }
export interface Ticket { id: string; game_id: number; user_id: number; region: string; rating: number; status: 'queued' | 'matched' | 'canceled' | 'expired'; room_id: string | null; created_at: string; expires_at: string }
export interface Message { id: number; room_id: string; user_id: number; username: string; client_id: string; content: string; created_at: string }
export interface Rank { game_id: number; user_id: number; username: string; score: number; wins: number; played: number; rank: number }
export interface LiveEvent { id: string; type: string; data: unknown; occurred_at: string }
export interface PendingMessage { client_id: string; room_id: string; content: string; state: 'sending' | 'failed' }
