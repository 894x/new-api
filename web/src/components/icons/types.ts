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
import type { ComponentType, SVGProps } from 'react'

export interface StudioIconProps extends SVGProps<SVGSVGElement> {
  size?: number | string
  strokeWidth?: number | string
  absoluteStrokeWidth?: boolean
}

export type StudioIcon = ComponentType<StudioIconProps>

export type LucideIcon = StudioIcon

/**
 * Shared pastel watercolor fill tokens aligned with the homepage Studio
 * hand-drawn SVG navigation icons (light + dark tuned).
 */
export const STUDIO_TINT = {
  sky: 'fill-sky-400/20 dark:fill-sky-400/25',
  skySoft: 'fill-sky-400/20 stroke-none dark:fill-sky-400/25',
  emerald: 'fill-emerald-400/20 dark:fill-emerald-400/25',
  emeraldSoft: 'fill-emerald-400/20 stroke-none dark:fill-emerald-400/25',
  violet: 'fill-violet-400/20 dark:fill-violet-400/25',
  violetSoft: 'fill-violet-400/20 stroke-none dark:fill-violet-400/25',
  indigo: 'fill-indigo-400/20 dark:fill-indigo-400/25',
  indigoSoft: 'fill-indigo-400/20 stroke-none dark:fill-indigo-400/25',
  amber: 'fill-amber-400/25 dark:fill-amber-400/28',
  amberSoft: 'fill-amber-400/25 stroke-none dark:fill-amber-400/28',
  amberAccent: 'fill-amber-400/40 dark:fill-amber-400/45',
  teal: 'fill-teal-400/20 dark:fill-teal-400/25',
  tealSoft: 'fill-teal-400/20 stroke-none dark:fill-teal-400/25',
  rose: 'fill-rose-400/20 dark:fill-rose-400/25',
  roseSoft: 'fill-rose-400/20 stroke-none dark:fill-rose-400/25',
  pink: 'fill-pink-400/20 dark:fill-pink-400/25',
  pinkSoft: 'fill-pink-400/20 stroke-none dark:fill-pink-400/25',
  pinkAccent: 'fill-pink-400/35 dark:fill-pink-400/40',
} as const

/** Soft organic watercolor puddle path used behind open-stroke glyphs */
export const PUDDLE_ROUND =
  'M5.6 12 C5.5 8.1 8.2 5.4 12 5.5 C15.9 5.4 18.6 8.1 18.5 12 C18.6 15.9 15.9 18.6 12 18.5 C8.2 18.6 5.5 15.9 5.6 12 Z'

export const PUDDLE_SM =
  'M7 12 C6.9 9 9.1 6.9 12 7 C15 6.9 17.1 9 17 12 C17.1 15 15 17.1 12 17 C9.1 17.1 6.9 15 7 12 Z'
