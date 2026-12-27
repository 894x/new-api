/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export const errorEvent = 'request.error_logged'
export const creditEvent = 'topup.succeeded'
export type Delivery = {
  id: number
  endpoint_id: string
  event_id: string
  type: string
  status: string
  attempts: number
  http_status: number
  failure: string
  duration_ms: number
  updated_at: number
  next_attempt_at: number
}
export type HookInput = {
  name: string
  url: string
  enabled: boolean
  errors: boolean
  topups: boolean
  version: number
  filters: {
    channels: number[]
    models: string[]
    status_codes: number[]
    providers: string[]
  }
}
export type Endpoint = Omit<HookInput, 'url'> & {
  id: string
  host: string
  invalid_filters?: boolean
  last?: Delivery
}
type Result<T> = { success: boolean; data: T; message?: string }
const base = '/api/event-hooks/'
export async function listHooks() {
  const res = await api.get<Result<Endpoint[]>>(base)
  return requireServerSuccess(res.data).data
}
export async function listDeliveries(params: Record<string, string | number>) {
  const res = await api.get<Result<{ items: Delivery[]; more: boolean }>>(
    `${base}deliveries`,
    { params }
  )
  return requireServerSuccess(res.data).data
}
export type HookAction =
  | { kind: 'save'; id?: string; input: HookInput }
  | { kind: 'test'; id: string; type: string }
  | { kind: 'rotate' | 'delete'; id: string }
  | { kind: 'replay'; id: number }

export async function performHookAction(action: HookAction): Promise<string> {
  const path = base + (action.id ?? '')
  type Receipt = Result<{ secret?: string } | null>
  switch (action.kind) {
    case 'save': {
      const res = action.id
        ? await api.post<Receipt>(path, action.input)
        : await api.put<Receipt>(base, action.input)
      return requireServerSuccess(res.data).data?.secret ?? ''
    }
    case 'rotate':
      return (
        requireServerSuccess((await api.post<Receipt>(`${path}/rotate`)).data)
          .data?.secret ?? ''
      )
    case 'delete':
      requireServerSuccess((await api.delete(path)).data)
      break
    case 'test':
      requireServerSuccess(
        (await api.post(`${path}/test`, {}, { params: { type: action.type } }))
          .data
      )
      break
    case 'replay':
      requireServerSuccess(
        (await api.post(`${base}deliveries/${action.id}/replay`)).data
      )
      break
  }
  return ''
}
