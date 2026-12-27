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
import type { ParameterCapabilityConfig } from '@/features/channels/types'
import { api } from '@/lib/api'
import {
  createServerError,
  requireServerSuccess,
} from '@/lib/server-error-message'

export interface BodyPolicy {
  policy_version?: number
  parameter_capabilities?: ParameterCapabilityConfig
  param_override?: Record<string, unknown>
}

export type PublicBodyPolicy = BodyPolicy & { model: string }
export type UserBodyPolicy = PublicBodyPolicy & {
  routing_group: string
  revision: string
}
export type ChannelBodyPolicy = BodyPolicy & {
  channel_type?: number
  upstream_model: string
  normalized_pass_through?: boolean
}

export type ParameterPolicyRelease = {
  media_mode?: 'support_only'
  revision?: string
  source_digest: string
  user_id: number
  model: PublicBodyPolicy
  users: Record<string, UserBodyPolicy[]>
  channels: Record<string, ChannelBodyPolicy>
}

export type PolicySources = Omit<ParameterPolicyRelease, 'revision'> & {
  active_revision: string
  pass_through: Record<string, boolean>
  cross_protocol?: Record<string, boolean>
  fixed_body?: Record<string, boolean>
  groups: Record<string, string[]>
}

export type PolicyRisk = 'green' | 'yellow' | 'red'
export interface PolicyMigration {
  sources: PolicySources
  active?: ParameterPolicyRelease
  draft: ParameterPolicyRelease
  risk: PolicyRisk
  findings: Array<{
    risk: PolicyRisk
    scope: string
    reason: string
    path?: string
    before?: unknown
    after?: unknown
  }>
}

export interface PolicySimulationInput {
  draft: ParameterPolicyRelease
  user_id: number
  group: string
  request_path: string
  body: Record<string, unknown>
}

export interface PolicySimulation {
  groups: Array<{
    group: string
    admitted: boolean
    normalized?: Record<string, unknown>
    error?: string
    channels: Array<{
      channel_id: number
      legacy_eligible?: boolean
      legacy_final?: Record<string, unknown>
      eligible: boolean
      final?: Record<string, unknown>
      error?: string
      verified: boolean
    }>
  }>
}

export interface PublishPolicy {
  draft: ParameterPolicyRelease
  expected_revision: string
  reviewed: boolean
  backup_verified: boolean
  nodes_ready: boolean
}

export interface RollbackPolicy {
  model: string
  user_id: number
  expected_revision: string
}

type PolicyResponse<T> = { success: boolean; message?: string; data?: T }

function result<T>(response: PolicyResponse<T>): T {
  const payload = requireServerSuccess(response)
  if (!payload.success || !payload.data) throw createServerError(response)
  return payload.data
}

const root = '/api/models/parameter-policy/'

export async function analyzePolicy(
  model: string,
  userId: number
): Promise<PolicyMigration> {
  const response = await api.get<PolicyResponse<PolicyMigration>>(
    `${root}migration`,
    {
      params: { model, user_id: userId },
    }
  )
  return result(response.data)
}

export async function simulatePolicy(
  input: PolicySimulationInput
): Promise<PolicySimulation> {
  const response = await api.post<PolicyResponse<PolicySimulation>>(
    `${root}simulate`,
    input
  )
  return result(response.data)
}

export async function changePolicyRelease(
  input: PublishPolicy | RollbackPolicy
): Promise<{ revision: string }> {
  const action = 'draft' in input ? 'publish' : 'rollback'
  const response = await api.post<PolicyResponse<{ revision: string }>>(
    root + action,
    input
  )
  return result(response.data)
}
