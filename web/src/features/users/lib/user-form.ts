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
import { z } from 'zod'

import {
  ADMIN_ROLE_KEY,
  normalizeAdminPermissions,
  type PermissionCatalog,
  type AdminPermissionMatrix,
} from '@/lib/admin-permissions'
import { quotaUnitsToDollars } from '@/lib/format'
import { ROLE } from '@/lib/roles'

import { DEFAULT_GROUP } from '../constants'
import {
  dashboardRateLimitPoliciesSchema,
  dashboardRateLimitsSchema,
  userRateLimitSchema,
  logQueryRateLimitPolicySchema,
  userStreamUsageSchema,
  type UserFormData,
  type User,
} from '../types'

// ============================================================================
// Form Schema
// ============================================================================

export const userFormSchema = z.object({
  username: z.string().min(1, 'Username is required'),
  display_name: z.string().optional(),
  password: z.string().optional(),
  role: z.number().optional(),
  quota_dollars: z.number().optional(),
  credit_limit: z.number().optional(),
  group: z.string().optional(),
  remark: z.string().optional(),
  dashboard_rate_limits: dashboardRateLimitsSchema.optional(),
  dashboard_rate_limit_policies: dashboardRateLimitPoliciesSchema.optional(),
  log_query_rate_limit: userRateLimitSchema.optional(),
  log_query_rate_limit_policy: logQueryRateLimitPolicySchema.optional(),
  stream_usage: userStreamUsageSchema.optional(),
  admin_permissions: z
    .record(z.string(), z.record(z.string(), z.boolean()))
    .optional(),
})

export type UserFormValues = z.infer<typeof userFormSchema>

// ============================================================================
// Form Defaults
// ============================================================================

export const USER_FORM_DEFAULT_VALUES: UserFormValues = {
  username: '',
  display_name: '',
  password: '',
  role: 1, // Default to common user
  quota_dollars: 0,
  credit_limit: 0,
  group: DEFAULT_GROUP,
  remark: '',
  // Filled against the backend catalog at render time; see UsersMutateDrawer.
  admin_permissions: {},
}

// ============================================================================
// Form Data Transformation
// ============================================================================

/**
 * Transform form data to API payload
 */
export function transformFormDataToPayload(
  data: UserFormValues,
  userId?: number,
  catalog?: PermissionCatalog,
  dirtyLimits?: Partial<
    Record<keyof NonNullable<UserFormValues['dashboard_rate_limits']>, boolean>
  >
): UserFormData & { id?: number } {
  const payload: UserFormData & { id?: number } = {
    username: data.username,
    display_name: data.display_name || data.username,
    password: data.password || undefined,
  }

  const role = userId === undefined ? data.role || 1 : (data.role ?? 0)

  // Root may grant explicit capabilities to either an administrator or an
  // ordinary user. Ordinary users have an empty role baseline.
  if (catalog && catalog.resources.length > 0) {
    payload.admin_permissions = normalizeAdminPermissions(
      data.admin_permissions as AdminPermissionMatrix | undefined,
      catalog,
      role >= ROLE.ADMIN ? ADMIN_ROLE_KEY : null
    )
  }

  // For create: only send required fields
  if (userId === undefined) {
    payload.role = role
  } else {
    // For update: quota is adjusted atomically via /api/user/manage, not sent here
    payload.group = data.group
    payload.remark = data.remark || undefined
    payload.id = userId
    payload.log_query_rate_limit = data.log_query_rate_limit
    if (
      data.dashboard_rate_limit_policies &&
      data.dashboard_rate_limits &&
      dirtyLimits
    ) {
      const changes: UserFormData['dashboard_rate_limits'] = {}
      for (const key of ['login', 'refresh', 'api', 'search'] as const) {
        if (dirtyLimits[key]) changes[key] = data.dashboard_rate_limits[key]
      }
      if (Object.keys(changes).length) payload.dashboard_rate_limits = changes
    }
  }

  return payload
}

/**
 * Transform user data to form defaults. The admin permission matrix is passed
 * through as-is (the backend already returns a full matrix); it is filled against
 * the catalog at render time in UsersMutateDrawer.
 */
export function transformUserToFormDefaults(user: User): UserFormValues {
  return {
    username: user.username,
    display_name: user.display_name,
    password: '',
    role: user.role,
    quota_dollars: quotaUnitsToDollars(user.quota),
    credit_limit: user.credit_limit ?? 0,
    group: user.group || DEFAULT_GROUP,
    remark: user.remark || '',
    dashboard_rate_limits: user.dashboard_rate_limits,
    dashboard_rate_limit_policies: user.dashboard_rate_limit_policies,
    log_query_rate_limit: user.log_query_rate_limit ?? 0,
    log_query_rate_limit_policy: user.log_query_rate_limit_policy,
    stream_usage: user.stream_usage,
    admin_permissions: user.admin_permissions ?? {},
  }
}
