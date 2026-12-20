export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string) { super(message) }
}
export async function api<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  let response: Response
  try { response = await fetch(`/api/v1${path}`, { method, credentials: 'include', headers: body === undefined ? {} : { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) }) }
  catch { throw new ApiError(0, 'network_error', '网络连接失败，请检查连接后重试') }
  if (response.status === 204) return undefined as T
  let data: unknown
  try { data = await response.json() } catch { throw new ApiError(response.status, 'invalid_response', '服务响应异常，请稍后重试') }
  if (!response.ok) {
    const e = data as { error?: { code: string; message: string } }
    throw new ApiError(response.status, e.error?.code ?? 'unknown', e.error?.message ?? '请求失败')
  }
  return data as T
}
export function mergeMessages(current: import('./types').Message[], incoming: import('./types').Message[]) {
  const byID = new Map(current.map(m => [m.id, m]))
  for (const m of incoming) byID.set(m.id, m)
  return [...byID.values()].sort((a, b) => a.id - b.id)
}
