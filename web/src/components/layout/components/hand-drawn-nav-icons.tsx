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
import type { SVGProps } from 'react'

import { cn } from '@/lib/utils'

interface DoodleIconProps extends SVGProps<SVGSVGElement> {
  href: string
  external?: boolean
}

function baseProps(className?: string): SVGProps<SVGSVGElement> {
  return {
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 1.75,
    strokeLinecap: 'round',
    strokeLinejoin: 'round',
    'aria-hidden': true,
    className: cn('size-[17px] shrink-0 overflow-visible', className),
  }
}

/** Cozy hand-drawn cottage with puff of smoke */
function DoodleHomeIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M4.2 11.4 C7.4 7.8 9.8 5.6 12 4.2 C14.3 5.7 16.9 7.9 19.8 11.3 C19.3 11.7 18.6 11.8 18.1 11.8 L18 18.4 C18 19.5 17.2 20.1 16 20.1 L8.2 20.1 C6.9 20.1 6.1 19.4 6.1 18.2 L6 11.8 C5.3 11.8 4.7 11.7 4.2 11.4 Z'
        className='fill-sky-400/20 stroke-none dark:fill-sky-400/25'
      />
      <path d='M3.8 11.6 C7 8.1 9.7 5.5 12 4.1 C14.5 5.6 17.1 8.1 20.2 11.4' />
      <path d='M6.1 10.7 C6 13.7 6.1 16.3 6.2 18.4 C6.3 19.5 7.1 20.1 8.3 20.1 L15.8 20 C17 20 17.8 19.3 17.9 18.2 C18 16.1 18 13.5 17.9 10.8' />
      <path d='M10.1 20 C10 17.6 10.2 15.8 10.4 15.1 C10.7 14.3 13.3 14.3 13.6 15.1 C13.9 15.9 14 17.6 13.9 20' />
      <path d='M16.2 6.6 L16.2 4.6 C16.2 4.2 16.8 4.1 17.5 4.2 L17.6 7.8' />
      <path d='M17.2 2.7 C17.6 2.1 18.4 2.1 18.7 2.6' strokeWidth='1.4' />
    </svg>
  )
}

/** Squishy cute mini console screen with cheerful prompt */
function DoodleConsoleIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M4.4 6.2 C4.5 4.9 5.5 4.2 7.2 4.2 C10.6 4 13.8 4 16.8 4.2 C18.6 4.3 19.6 5.1 19.7 6.5 C19.9 9.7 19.9 13.3 19.6 16.7 C19.5 18.3 18.4 19.3 16.6 19.4 C13.4 19.6 10.4 19.6 7.3 19.4 C5.4 19.3 4.4 18.3 4.3 16.6 C4.1 13.4 4.1 9.6 4.4 6.2 Z'
        className='fill-emerald-400/20 dark:fill-emerald-400/25'
      />
      <path d='M7.8 10.1 C8.8 10.9 9.5 11.4 10.2 11.9 C9.4 12.6 8.7 13.2 7.8 14' />
      <path d='M12.2 14.1 C13.5 14 14.8 14 16 14.1' />
      <circle cx='8' cy='7.1' r='0.6' fill='currentColor' stroke='none' />
      <circle cx='10.4' cy='7.1' r='0.6' fill='currentColor' stroke='none' />
    </svg>
  )
}

/** Chubby hand-drawn sparkle tag for Model Square / Pricing */
function DoodlePricingIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M4.8 5.2 C4.9 4.2 5.9 3.9 7.6 4 C9.6 4.1 11.2 4.3 12.1 5 C14.6 7.3 17.1 9.8 19.4 12.3 C20.2 13.2 20.1 14.4 19.1 15.4 C17.6 17 16.1 18.4 14.6 19.6 C13.7 20.3 12.6 20.2 11.7 19.3 C9.2 16.9 6.9 14.4 4.9 12 C4.3 11.2 4.2 9.8 4.4 7.8 C4.5 6.8 4.6 5.8 4.8 5.2 Z'
        className='fill-violet-400/20 dark:fill-violet-400/25'
      />
      <circle cx='8.4' cy='8.2' r='1.35' />
      <path
        d='M13.3 11.5 C13.6 12.6 14.1 13.1 15.2 13.4 C14.1 13.7 13.6 14.2 13.3 15.3 C13 14.2 12.5 13.7 11.4 13.4 C12.5 13.1 13 12.6 13.3 11.5 Z'
        strokeWidth='1.4'
      />
    </svg>
  )
}

/** Plump hand-drawn open model sketchbook with cute bookmark */
function DoodleModelDocsIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M3.8 6.4 C6.2 5.4 9.2 5.7 12 7.2 C14.8 5.7 17.8 5.4 20.2 6.4 C20.4 10.3 20.3 14.2 20 18.1 C17.4 17.2 14.6 17.4 12 19 C9.4 17.4 6.6 17.2 4 18.1 C3.7 14.2 3.6 10.3 3.8 6.4 Z'
        className='fill-indigo-400/20 dark:fill-indigo-400/25'
      />
      <path d='M12 7.3 C12 11.1 12 15 12 18.9' />
      <path d='M6.8 10.3 C7.9 10.1 8.8 10.2 9.6 10.5' strokeWidth='1.5' />
      <path d='M6.8 13.4 C7.8 13.2 8.7 13.3 9.5 13.6' strokeWidth='1.5' />
      <path d='M14.4 10.5 C15.3 10.2 16.2 10.1 17.2 10.3' strokeWidth='1.5' />
      <path d='M15.4 3.4 L15.4 6.2' strokeWidth='1.5' />
    </svg>
  )
}

/** Cute puffy hand-drawn crown with round pearls for Rankings */
function DoodleRankingsIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M4.2 9.6 C5.8 11.3 7.1 12.1 8.2 11.7 C9.6 11.1 10.7 8.9 12 6.6 C13.3 8.9 14.4 11.1 15.8 11.7 C16.9 12.1 18.2 11.3 19.8 9.6 C19.5 12.8 19 15.6 18.4 17.9 C16.1 18.6 14 18.9 12 18.9 C10 18.9 7.9 18.6 5.6 17.9 C5 15.6 4.5 12.8 4.2 9.6 Z'
        className='fill-amber-400/25 dark:fill-amber-400/28'
      />
      <circle cx='3.9' cy='7.8' r='1.1' className='fill-amber-400/40' />
      <circle cx='12' cy='4.8' r='1.2' className='fill-amber-400/40' />
      <circle cx='20.1' cy='7.8' r='1.1' className='fill-amber-400/40' />
      <path d='M7.2 15.4 C9.6 15.9 14.4 15.9 16.8 15.4' strokeWidth='1.5' />
    </svg>
  )
}

/** Chubby rounded calculator with cute coin bubble for Token Cost */
function DoodleTokenCostIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M5.6 4.9 C5.7 3.9 6.7 3.5 9.2 3.5 L14.8 3.5 C17.3 3.5 18.3 4 18.4 5.1 C18.6 9.8 18.6 14.5 18.4 18.9 C18.3 20 17.2 20.5 14.7 20.5 L9.3 20.5 C6.8 20.5 5.7 20 5.6 18.9 C5.4 14.5 5.4 9.8 5.6 4.9 Z'
        className='fill-teal-400/20 dark:fill-teal-400/25'
      />
      <path
        d='M8.1 6.7 C10.4 6.5 13.6 6.5 15.9 6.7 C16 7.8 16 8.9 15.8 9.8 C13.5 10 10.5 10 8.2 9.8 C8 8.9 8 7.8 8.1 6.7 Z'
        strokeWidth='1.5'
      />
      <circle cx='9' cy='13.2' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='12' cy='13.2' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='15' cy='13.2' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='9' cy='16.6' r='0.95' fill='currentColor' stroke='none' />
      <path d='M11.6 16.6 L15.4 16.6' strokeWidth='2' />
    </svg>
  )
}

/** Cozy hand-drawn notebook with cute ribbon bookmark for Docs */
function DoodleDocsIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M5.7 5 C5.8 4 6.8 3.6 8.6 3.6 L16.2 3.7 C17.7 3.7 18.5 4.4 18.6 5.8 C18.8 10 18.7 14.2 18.5 18.3 C18.4 19.6 17.5 20.3 16 20.3 L8.2 20.2 C6.6 20.2 5.7 19.5 5.6 18.1 C5.4 13.7 5.5 9.2 5.7 5 Z'
        className='fill-rose-400/20 dark:fill-rose-400/25'
      />
      <path d='M8.8 9.2 C10.9 9 13.2 9 15.2 9.2' strokeWidth='1.55' />
      <path d='M8.8 12.6 C10.6 12.5 12.6 12.5 14.4 12.6' strokeWidth='1.55' />
      <path d='M8.8 16 C10.2 15.9 11.4 15.9 12.5 16' strokeWidth='1.55' />
      <path
        d='M13.5 3.7 L13.5 7.4 L14.9 6.3 L16.2 7.4 L16.2 3.7'
        strokeWidth='1.45'
      />
    </svg>
  )
}

/** Cute plump hand-drawn speech bubble with tiny heart for About */
function DoodleAboutIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M12 4.3 C16.9 4.2 20.2 7.1 20.2 11.1 C20.2 15.1 16.8 17.9 12.2 17.9 C11.1 17.9 10 17.8 9 17.5 C7.5 18.7 6 19.4 4.7 19.6 C5.2 18.2 5.6 17 5.7 15.8 C4.4 14.6 3.8 13 3.8 11.2 C3.8 7.2 7.1 4.4 12 4.3 Z'
        className='fill-pink-400/20 dark:fill-pink-400/25'
      />
      <path
        d='M12 13.9 C10.1 12.6 9.1 11.5 9.2 10.3 C9.3 9.3 10.3 8.8 11.1 9.2 C11.5 9.4 11.8 9.8 12 10.2 C12.2 9.8 12.5 9.4 12.9 9.2 C13.7 8.8 14.7 9.3 14.8 10.3 C14.9 11.5 13.9 12.6 12 13.9 Z'
        className='fill-pink-400/35'
        strokeWidth='1.45'
      />
    </svg>
  )
}

/** Cute hand-drawn 4-point sparkle fallback */
function DoodleSparkleIcon(props: { className?: string }) {
  return (
    <svg {...baseProps(props.className)}>
      <path
        d='M12 3.8 C12.8 8.3 15.7 11.2 20.2 12 C15.7 12.8 12.8 15.7 12 20.2 C11.2 15.7 8.3 12.8 3.8 12 C8.3 11.2 11.2 8.3 12 3.8 Z'
        className='fill-sky-400/20 dark:fill-sky-400/25'
      />
    </svg>
  )
}

export function DoodleNavIcon(props: DoodleIconProps) {
  const path = props.href.trim().toLowerCase()

  if (path === '/' || path === '') {
    return <DoodleHomeIcon className={props.className} />
  }
  if (path.startsWith('/dashboard') || path.startsWith('/console')) {
    return <DoodleConsoleIcon className={props.className} />
  }
  if (path.startsWith('/pricing')) {
    return <DoodlePricingIcon className={props.className} />
  }
  if (path.startsWith('/model-docs')) {
    return <DoodleModelDocsIcon className={props.className} />
  }
  if (path.startsWith('/rankings')) {
    return <DoodleRankingsIcon className={props.className} />
  }
  if (path.startsWith('/token-cost')) {
    return <DoodleTokenCostIcon className={props.className} />
  }
  if (path.startsWith('/about')) {
    return <DoodleAboutIcon className={props.className} />
  }
  if (props.external || path.startsWith('/docs') || path.includes('docs')) {
    return <DoodleDocsIcon className={props.className} />
  }

  return <DoodleSparkleIcon className={props.className} />
}
