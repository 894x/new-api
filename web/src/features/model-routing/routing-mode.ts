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
export const ROUTING_MODES = ['priority', 'smart'] as const
export type RoutingMode = (typeof ROUTING_MODES)[number]

export const ROUTING_MODE_LABELS = {
  priority: 'Priority routing',
  smart: 'Smart routing',
} as const satisfies Record<RoutingMode, string>

export function isRoutingMode(value: unknown): value is RoutingMode {
  return ROUTING_MODES.some((mode) => mode === value)
}
