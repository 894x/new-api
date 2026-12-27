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
import type { AxiosRequestConfig } from 'axios'

import type { RateLimitSnapshot } from '@/components/rate-limit-usage'
import type {
  ParameterCapability,
  ParameterCapabilityConfig,
} from '@/features/channels/types'
import type { ModelRequestPolicy } from '@/features/models/api'
import type { BillingUsageSchema } from '@/features/pricing/types'
import type { PermissionCatalog } from '@/lib/admin-permissions'
import { api } from '@/lib/api'
import type { CustomOAuthBinding } from '@/lib/oauth'
import { requireServerSuccess } from '@/lib/server-error-message'

import type {
  User,
  GetUsersParams,
  GetUsersResponse,
  SearchUsersParams,
  UserFormData,
  ManageUserAction,
  ManageUserQuotaPayload,
  UserGroupConfig,
  UpdateUserGroupConfigPayload,
  ApiResponse,
  UserChannelRoutingConfig,
  UserChannelRoutingPatch,
} from './types'

export type UserRequestPolicy = ModelRequestPolicy & {
  routing_group: string
  revision: string
}

type CapabilityMap = Record<string, ParameterCapability>

export type UserCapabilityPreview = {
  policy_version?: number
  public_parameter_capabilities?: CapabilityMap | null
  model: CapabilityMap | null
  user: CapabilityMap | null
  channels: Array<{
    channel_id: number
    channel_name: string
    invalid?: boolean
    pass_through?: boolean
    channel: CapabilityMap | null
    effective: CapabilityMap | null
  }>
}

export async function previewUserCapabilities(
  userId: number,
  group: string,
  model: string,
  capabilities: ParameterCapabilityConfig
) {
  const response = await api.post<ApiResponse<UserCapabilityPreview>>(
    `/api/user/${userId}/request-policy/preview`,
    { model, routing_group: group, parameter_capabilities: capabilities }
  )
  return requireServerSuccess(response.data).data ?? null
}

export async function getUserRequestPolicies(id: number) {
  const response = await api.get<
    ApiResponse<{
      groups: Record<string, string[]>
      policies: UserRequestPolicy[]
    }>
  >(`/api/user/${id}/request-policy`)
  return requireServerSuccess(response.data).data
}

export async function saveUserRequestPolicy(
  id: number,
  policy: UserRequestPolicy
) {
  const response = await api.put<ApiResponse<null>>(
    `/api/user/${id}/request-policy`,
    policy
  )
  return requireServerSuccess(response.data)
}

export async function getUserRateLimitUsage(id: number, model: string) {
  const response = await api.get<
    ApiResponse<{
      limits: [number, number, number]
      requests: RateLimitSnapshot
      tokens: RateLimitSnapshot
    }>
  >(`/api/user/${id}/rate-limit-usage`, { params: { model } })
  return requireServerSuccess(response.data).data ?? null
}

export async function getUserChannelRouting(
  id: number,
  model = '',
  routingGroup?: string
) {
  const response = await api.get<ApiResponse<UserChannelRoutingConfig>>(
    `/api/user/${id}/channel-routing-overrides`,
    {
      params: {
        model,
        ...(routingGroup ? { routing_group: routingGroup } : {}),
      },
    }
  )
  return requireServerSuccess(response.data)
}

export async function patchUserChannelRouting(
  id: number,
  payload: UserChannelRoutingPatch
) {
  const response = await api.patch<ApiResponse<null>>(
    `/api/user/${id}/channel-routing-overrides`,
    payload
  )
  return requireServerSuccess(response.data)
}

// A step-up proof is single-use, so the request carrying it must never be
// replayed by the auth-refresh interceptor; it refreshes first instead.
function securityProofConfig(proofToken?: string): AxiosRequestConfig {
  if (!proofToken) return {}
  return {
    headers: { 'X-Security-Proof': proofToken },
    singleUseAuthorization: true,
  }
}

// ============================================================================
// User Management APIs
// ============================================================================

/**
 * Get paginated users list
 */
export async function getUsers(
  params: GetUsersParams = {}
): Promise<GetUsersResponse> {
  const { p = 1, page_size = 10, sort_by, sort_order } = params
  const res = await api.get('/api/user/', {
    params: {
      p,
      page_size,
      sort_by,
      sort_order,
    },
  })
  return res.data
}

/**
 * Search users by keyword or group
 */
export async function searchUsers(
  params: SearchUsersParams
): Promise<GetUsersResponse> {
  const {
    keyword = '',
    group = '',
    role = '',
    status = '',
    p = 1,
    page_size = 10,
    sort_by,
    sort_order,
  } = params
  const queryParams = new URLSearchParams()
  queryParams.set('keyword', keyword)
  queryParams.set('group', group)
  if (role) queryParams.set('role', role)
  if (status) queryParams.set('status', status)
  queryParams.set('p', String(p))
  queryParams.set('page_size', String(page_size))
  if (sort_by) queryParams.set('sort_by', sort_by)
  if (sort_order) queryParams.set('sort_order', sort_order)
  const res = await api.get(`/api/user/search?${queryParams.toString()}`)
  return res.data
}

/**
 * Get single user by ID
 */
export async function getUser(id: number): Promise<ApiResponse<User>> {
  const res = await api.get(`/api/user/${id}`)
  return res.data
}

/**
 * Creating an administrator or assigning delegated permissions requires an
 * `admin.user.create` proof.
 */
export async function createUser(
  data: UserFormData,
  proofToken?: string
): Promise<ApiResponse<User>> {
  const res = await api.post(
    '/api/user/',
    data,
    securityProofConfig(proofToken)
  )
  return res.data
}

/**
 * Update an existing user. Changing the password or the admin permission
 * matrix requires an `admin.user.update` proof.
 */
export async function updateUser(
  data: UserFormData & { id: number },
  proofToken?: string
): Promise<ApiResponse<Partial<User>>> {
  const res = await api.put('/api/user/', data, securityProofConfig(proofToken))
  return res.data
}

/**
 * Delete a single user (hard delete); requires an `admin.user.delete` proof
 */
export async function deleteUser(
  id: number,
  proofToken: string
): Promise<ApiResponse> {
  const res = await api.delete(
    `/api/user/${id}/`,
    securityProofConfig(proofToken)
  )
  return res.data
}

/**
 * Manage user (promote, demote, enable, disable, delete); requires an
 * `admin.user.manage` proof (`admin.user.delete` for deletion)
 */
export async function manageUser(
  id: number,
  action: ManageUserAction,
  proofToken: string
): Promise<ApiResponse<Partial<User>>> {
  const res = await api.post(
    '/api/user/manage',
    { id, action },
    securityProofConfig(proofToken)
  )
  return res.data
}

/**
 * Adjust user quota atomically (add/subtract/override)
 */
export async function adjustUserQuota(
  payload: ManageUserQuotaPayload
): Promise<ApiResponse<Partial<User>>> {
  const res = await api.post('/api/user/manage', payload)
  return res.data
}

/**
 * Reset user's Passkey registration; requires an `admin.user.passkey.reset` proof
 */
export async function resetUserPasskey(
  id: number,
  proofToken: string
): Promise<ApiResponse> {
  const res = await api.delete(
    `/api/user/${id}/reset_passkey`,
    securityProofConfig(proofToken)
  )
  return res.data
}

/**
 * Reset user's Two-Factor Authentication setup; requires an
 * `admin.user.2fa.disable` proof
 */
export async function resetUserTwoFA(
  id: number,
  proofToken: string
): Promise<ApiResponse> {
  const res = await api.delete(
    `/api/user/${id}/2fa`,
    securityProofConfig(proofToken)
  )
  return res.data
}

/**
 * Get all available groups
 */
export async function getGroups(): Promise<ApiResponse<string[]>> {
  const res = await api.get('/api/group/')
  return res.data
}

export async function getUserGroupConfig(
  id: number
): Promise<ApiResponse<UserGroupConfig>> {
  const res = await api.get(`/api/user/${id}/group-config`)
  return res.data
}

export async function getCustomerPriceSchema(
  id: number,
  model: string
): Promise<BillingUsageSchema> {
  const response = await api.get<ApiResponse<BillingUsageSchema>>(
    `/api/user/${id}/group-config/price-schema`,
    { params: { model } }
  )
  return requireServerSuccess(response.data).data ?? {}
}

export async function updateUserGroupConfig(
  id: number,
  data: UpdateUserGroupConfigPayload
): Promise<ApiResponse<UserGroupConfig>> {
  const res = await api.put(`/api/user/${id}/group-config`, data)
  return res.data
}

export async function createDedicatedUserGroup(
  id: number,
  group: string,
  revision: string
): Promise<ApiResponse<UserGroupConfig>> {
  const res = await api.post(`/api/user/${id}/group-config/dedicated`, {
    group,
    revision,
  })
  return res.data
}

/**
 * Get the permission catalog (resources, actions, and role baselines).
 * Source of truth lives in the backend authz package.
 */
export async function getPermissionCatalog(): Promise<PermissionCatalog> {
  const res = await api.get('/api/authz/catalog')
  requireServerSuccess(res.data)
  return {
    resources: res.data?.data?.resources ?? [],
    roles: res.data?.data?.roles ?? [],
  }
}

// ============================================================================
// Admin Binding Management APIs
// ============================================================================

/**
 * Get user's custom OAuth bindings (admin)
 */
export async function getUserOAuthBindings(
  userId: number
): Promise<ApiResponse<CustomOAuthBinding[]>> {
  const res = await api.get(`/api/user/${userId}/oauth/bindings`)
  return res.data
}

/**
 * Clear a user's built-in binding (admin); requires an
 * `admin.user.binding.clear` proof bound to the binding type
 */
export async function adminClearUserBinding(
  userId: number,
  bindingType: string,
  proofToken: string
): Promise<ApiResponse> {
  const res = await api.delete(
    `/api/user/${userId}/bindings/${bindingType}`,
    securityProofConfig(proofToken)
  )
  return res.data
}

/**
 * Unbind custom OAuth for a user (admin); requires an
 * `admin.user.binding.clear` proof bound to the provider ID
 */
export async function adminUnbindCustomOAuth(
  userId: number,
  providerId: number,
  proofToken: string
): Promise<ApiResponse> {
  const res = await api.delete(
    `/api/user/${userId}/oauth/bindings/${providerId}`,
    securityProofConfig(proofToken)
  )
  return res.data
}
