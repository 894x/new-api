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
import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

import type { StudioIconProps } from './types'

export function StudioSvg(props: StudioIconProps & { children: ReactNode }) {
  const {
    size,
    strokeWidth,
    absoluteStrokeWidth: _absoluteStrokeWidth,
    color,
    stroke,
    className,
    width,
    height,
    'aria-hidden': ariaHidden,
    children,
    ...rest
  } = props

  const resolvedWidth = size ?? width ?? 24
  const resolvedHeight = size ?? height ?? 24
  const isLabeled = Boolean(
    rest['aria-label'] ||
    rest['aria-labelledby'] ||
    rest.role === 'img' ||
    rest.role === 'status'
  )

  return (
    <svg
      xmlns='http://www.w3.org/2000/svg'
      width={resolvedWidth}
      height={resolvedHeight}
      viewBox='0 0 24 24'
      fill='none'
      stroke={stroke ?? color ?? 'currentColor'}
      strokeWidth={strokeWidth ?? 1.75}
      strokeLinecap='round'
      strokeLinejoin='round'
      aria-hidden={ariaHidden ?? (isLabeled ? undefined : true)}
      className={cn('shrink-0 overflow-visible', className)}
      {...rest}
    >
      {children}
    </svg>
  )
}
