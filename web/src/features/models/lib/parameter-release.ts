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
import {
  analyzePolicy,
  type BodyPolicy,
  type ParameterPolicyRelease,
  type PolicyMigration,
} from '../parameter-policy-api'
import { updateDraft, type PolicyTarget } from './parameter-policy'

export type PolicyLocation =
  | { scope: 'model' }
  | { scope: 'channel'; channelId: string }
  | { scope: 'user'; userId: string; group: string }

export function releaseTarget(
  release: ParameterPolicyRelease,
  location: PolicyLocation
): PolicyTarget {
  if (location.scope !== 'user') return location
  const { userId, group } = location
  const index =
    release.users?.[userId]?.findIndex(
      (rule) =>
        rule.routing_group === group && rule.model === release.model.model
    ) ?? -1
  return { scope: 'user', userId, index }
}

export function releaseBody(
  release: ParameterPolicyRelease,
  location: PolicyLocation
): BodyPolicy | undefined {
  const target = releaseTarget(release, location)
  if (target.scope === 'model') return release.model
  if (target.scope === 'channel') return release.channels?.[target.channelId]
  return release.users?.[target.userId]?.[target.index]
}

export function applyBodyPatch(
  draft: ParameterPolicyRelease,
  location: PolicyLocation,
  patch: Partial<BodyPolicy>
) {
  const target = releaseTarget(draft, location)
  if (
    target.scope === 'user' &&
    target.index < 0 &&
    location.scope === 'user'
  ) {
    const rules = draft.users?.[target.userId] ?? []
    return {
      ...draft,
      users: {
        ...draft.users,
        [target.userId]: [
          ...rules,
          {
            model: draft.model.model,
            routing_group: location.group,
            revision: '',
            policy_version: 2,
            ...patch,
          },
        ],
      },
    }
  }
  return updateDraft(draft, target, patch)
}

function checkScope(report: PolicyMigration, model: string, userId: number) {
  const { sources, draft, active } = report
  if (
    !sources?.source_digest ||
    sources.model.model !== model ||
    sources.user_id !== userId ||
    draft?.model.model !== model ||
    draft.user_id !== userId ||
    draft.source_digest !== sources.source_digest ||
    (sources.active_revision && !active) ||
    (active &&
      (active.model.model !== model ||
        active.user_id !== userId ||
        active.revision !== sources.active_revision))
  ) {
    throw new Error('Invalid parameters')
  }
}

// A user publication is independent. Inherit live model-wide rules for its
// first draft without copying other users or their revision identifiers.
export async function loadParameterRelease(model: string, userId: number) {
  const report = await analyzePolicy(model, userId)
  checkScope(report, model, userId)
  const { active, sources } = report
  let draft =
    active?.media_mode === 'support_only' &&
    active.source_digest === sources.source_digest
      ? active
      : report.draft
  if (!userId || active) return { report, live: active, draft }

  const global = await analyzePolicy(model, 0)
  checkScope(global, model, 0)
  const live = global.active
  if (!live) return { report, live, draft }
  const base = live.media_mode === 'support_only' ? live : global.draft
  const scoped = draft.users?.[userId] ?? []
  const inherited = base.users?.[userId] ?? []
  const users = scoped.map((rule) => {
    const match = inherited.find(
      (item) =>
        item.routing_group === rule.routing_group && item.model === rule.model
    )
    return match ? { ...match, revision: rule.revision } : rule
  })
  for (const rule of inherited) {
    if (
      !scoped.some(
        (item) =>
          item.routing_group === rule.routing_group && item.model === rule.model
      )
    ) {
      users.push({ ...rule, revision: '' })
    }
  }
  const channels = { ...draft.channels }
  for (const [id, channel] of Object.entries(channels)) {
    const published = base.channels?.[id]
    if (
      published &&
      published.upstream_model === channel.upstream_model &&
      published.channel_type === channel.channel_type
    ) {
      channels[id] = published
    }
  }
  draft = {
    ...draft,
    model: base.model,
    channels,
    users: users.length ? { [userId]: users } : {},
  }
  return { report, live, draft }
}
