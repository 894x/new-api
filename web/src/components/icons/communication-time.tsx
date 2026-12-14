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
import { StudioSvg } from './studio-svg'
import { PUDDLE_ROUND, STUDIO_TINT, type StudioIconProps } from './types'

export function Bell(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4.3 C15.2 4.3 17.4 6.6 17.5 10.1 C17.6 12.7 18.3 14.6 19.5 16.1 C14.6 16.5 9.4 16.5 4.5 16.1 C5.7 14.6 6.4 12.7 6.5 10.1 C6.6 6.6 8.8 4.3 12 4.3 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M12 3.2 L12 4.3' />
      <path d='M9.6 18.6 C10.3 19.7 11.1 20.2 12 20.2 C12.9 20.2 13.7 19.7 14.4 18.6' />
    </StudioSvg>
  )
}

export function Blend(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='9.3' cy='9.3' r='5.1' className={STUDIO_TINT.violet} />
      <circle cx='14.7' cy='14.7' r='5.1' className={STUDIO_TINT.sky} />
    </StudioSvg>
  )
}

export function Calendar(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 7.6 C4.5 6.3 5.4 5.6 7.1 5.6 L16.9 5.6 C18.6 5.6 19.5 6.3 19.6 7.6 C19.8 11 19.8 14.4 19.6 17.7 C19.5 19.1 18.6 19.8 16.9 19.9 L7.1 19.9 C5.4 19.8 4.5 19.1 4.4 17.7 C4.2 14.4 4.2 11 4.4 7.6 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M8.4 3.6 L8.4 6.8' />
      <path d='M15.6 3.6 L15.6 6.8' />
      <path d='M4.5 10.1 C9.5 9.9 14.5 9.9 19.5 10.1' />
    </StudioSvg>
  )
}

export function CalendarClock(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 7.5 C4.5 6.3 5.4 5.6 7 5.6 L16.4 5.6 C18 5.6 18.9 6.3 19 7.5 L19 10.8 L12.4 10.8 L12.4 19.4 L7 19.4 C5.4 19.3 4.5 18.6 4.4 17.3 Z'
        className={STUDIO_TINT.indigoSoft}
      />
      <path d='M10.4 19.5 L7 19.5 C5.4 19.4 4.5 18.7 4.4 17.4 C4.2 14.2 4.2 10.8 4.4 7.5 C4.5 6.3 5.4 5.6 7 5.6 L16.4 5.6 C18 5.6 18.9 6.3 19 7.5 L19 10.4' />
      <path d='M8.2 3.7 L8.2 6.6' />
      <path d='M15.2 3.7 L15.2 6.6' />
      <path d='M4.5 9.9 L18.8 9.9' />
      <circle cx='16.2' cy='16.2' r='4' className={STUDIO_TINT.amber} />
      <path d='M16.2 14.4 L16.2 16.4 L17.6 17.2' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function CalendarDays(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 7.6 C4.5 6.3 5.4 5.6 7.1 5.6 L16.9 5.6 C18.6 5.6 19.5 6.3 19.6 7.6 C19.8 11 19.8 14.4 19.6 17.7 C19.5 19.1 18.6 19.8 16.9 19.9 L7.1 19.9 C5.4 19.8 4.5 19.1 4.4 17.7 C4.2 14.4 4.2 11 4.4 7.6 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M8.4 3.6 L8.4 6.8' />
      <path d='M15.6 3.6 L15.6 6.8' />
      <path d='M4.5 10.1 C9.5 9.9 14.5 9.9 19.5 10.1' />
      <circle cx='8.4' cy='13.6' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='12' cy='13.6' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='15.6' cy='13.6' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='8.4' cy='16.8' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='12' cy='16.8' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Clock3(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M12 7.4 C11.9 9 11.9 10.5 12 12 C13.5 12.1 14.9 12.1 16.2 12' />
      <circle cx='12' cy='12' r='0.8' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Headphones(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 13.8 C4.5 12.9 5.2 12.4 6.3 12.4 L7.4 12.4 C8.2 12.5 8.7 13 8.8 13.9 L8.8 17.5 C8.7 18.4 8.1 19 7.1 19.1 L6.2 19.1 C5.1 19 4.5 18.4 4.4 17.4 Z'
        className={STUDIO_TINT.pink}
      />
      <path
        d='M15.2 13.9 C15.3 13 15.8 12.5 16.6 12.4 L17.7 12.4 C18.8 12.4 19.5 12.9 19.6 13.8 L19.6 17.4 C19.5 18.4 18.9 19 17.8 19.1 L16.9 19.1 C15.9 19 15.3 18.4 15.2 17.5 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M4.5 13.6 C4.4 8.2 7.5 4.4 12 4.4 C16.5 4.4 19.6 8.2 19.5 13.6' />
    </StudioSvg>
  )
}

export function History(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M4.4 12.2 C4.6 16.5 8 19.7 12.3 19.6 C16.6 19.5 19.8 16.2 19.7 11.9 C19.6 7.6 16.3 4.4 12 4.5 C9.1 4.6 6.7 6 5.4 8.4' />
      <path d='M4.7 4.7 L4.8 8.5 L8.6 8.4' />
      <path d='M12 8.2 L12 12.2 L14.8 13.8' strokeWidth='1.6' />
    </StudioSvg>
  )
}

export function Languages(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.violetSoft} />
      <path d='M4.6 6.2 C7.3 6 10.1 6 12.8 6.2' />
      <path d='M8.7 4.2 L8.7 6.1' />
      <path d='M11.4 6.2 C10.6 9.5 8.5 12.4 5.2 14.2' />
      <path d='M6.6 8.6 C7.9 10.6 9.7 12.3 11.8 13.4' />
      <path d='M12.8 19.5 L16 11.4 L19.2 19.5' />
      <path d='M14 16.8 L18 16.8' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Mail(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.8 7.5 C3.9 6.2 4.9 5.5 6.6 5.5 C10.2 5.3 13.8 5.3 17.4 5.5 C19.1 5.6 20.1 6.3 20.2 7.6 C20.4 10.5 20.4 13.5 20.2 16.4 C20.1 17.7 19.1 18.4 17.4 18.5 C13.8 18.7 10.2 18.7 6.6 18.5 C4.9 18.4 3.9 17.7 3.8 16.4 C3.6 13.5 3.6 10.5 3.8 7.5 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M4.4 7.3 C7 9.4 9.5 11.2 12 12.8 C14.5 11.2 17 9.4 19.6 7.3' />
    </StudioSvg>
  )
}

export function Megaphone(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 10.2 C4.5 9.1 5.3 8.5 6.8 8.5 L9.4 8.5 C12.4 7.2 15.2 5.9 18 4.6 C18.9 4.3 19.6 4.9 19.7 6 L19.7 16.4 C19.6 17.5 18.9 18.1 18 17.8 C15.2 16.5 12.4 15.2 9.4 13.9 L6.8 13.9 C5.3 13.9 4.5 13.3 4.4 12.2 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M7.4 14.1 L8.5 19.1 C8.7 19.8 9.4 20.2 10.2 20 C11 19.8 11.4 19.2 11.2 18.4 L10.3 14.2' />
    </StudioSvg>
  )
}

export function MessageCircle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4.3 C16.9 4.2 20.2 7.1 20.2 11.1 C20.2 15.1 16.8 17.9 12.2 17.9 C11.1 17.9 10 17.8 9 17.5 C7.5 18.7 6 19.4 4.7 19.6 C5.2 18.2 5.6 17 5.7 15.8 C4.4 14.6 3.8 13 3.8 11.2 C3.8 7.2 7.1 4.4 12 4.3 Z'
        className={STUDIO_TINT.pink}
      />
      <circle cx='9.2' cy='11.2' r='0.9' fill='currentColor' stroke='none' />
      <circle cx='12' cy='11.2' r='0.9' fill='currentColor' stroke='none' />
      <circle cx='14.8' cy='11.2' r='0.9' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function MessageCircleWarning(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4.3 C16.9 4.2 20.2 7.1 20.2 11.1 C20.2 15.1 16.8 17.9 12.2 17.9 C11.1 17.9 10 17.8 9 17.5 C7.5 18.7 6 19.4 4.7 19.6 C5.2 18.2 5.6 17 5.7 15.8 C4.4 14.6 3.8 13 3.8 11.2 C3.8 7.2 7.1 4.4 12 4.3 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M12 8.2 C11.9 9.5 11.9 10.7 12 11.9' strokeWidth='1.65' />
      <circle cx='12' cy='14.5' r='0.9' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function MessageSquare(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.5 C4.5 5.2 5.5 4.5 7.2 4.5 C10.4 4.3 13.6 4.3 16.8 4.5 C18.5 4.6 19.5 5.3 19.6 6.6 C19.8 9.4 19.8 12.2 19.6 15 C19.5 16.3 18.5 17 16.8 17.1 L9.2 17.1 L5.4 19.8 C4.9 20.1 4.5 19.8 4.5 19.2 L4.4 16.6 C4.2 13.3 4.2 9.8 4.4 6.5 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M8.5 9.8 C10.8 9.6 13.2 9.6 15.5 9.8' strokeWidth='1.5' />
      <path d='M8.5 13 C10.2 12.9 11.8 12.9 13.4 13' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function MessageSquarePlusIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.5 C4.5 5.2 5.5 4.5 7.2 4.5 C10.4 4.3 13.6 4.3 16.8 4.5 C18.5 4.6 19.5 5.3 19.6 6.6 C19.8 9.4 19.8 12.2 19.6 15 C19.5 16.3 18.5 17 16.8 17.1 L9.2 17.1 L5.4 19.8 C4.9 20.1 4.5 19.8 4.5 19.2 L4.4 16.6 C4.2 13.3 4.2 9.8 4.4 6.5 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M12 8.2 C11.9 9.9 11.9 11.7 12 13.4' strokeWidth='1.6' />
      <path d='M9.4 10.8 C11.1 10.7 12.9 10.7 14.6 10.8' strokeWidth='1.6' />
    </StudioSvg>
  )
}

export function Shuffle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.violetSoft} />
      <path d='M4.2 16.8 C8.8 16.8 11.2 7.2 19.4 7.2' />
      <path d='M16.4 4.6 L19.6 7.2 L16.4 9.8' />
      <path d='M4.2 7.2 C7.2 7.2 9.1 9.1 10.6 11.2' />
      <path d='M13.5 14.3 C15 15.9 16.8 16.8 19.4 16.8' />
      <path d='M16.4 14.2 L19.6 16.8 L16.4 19.4' />
    </StudioSvg>
  )
}

export function Telescope(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 11.1 L16.6 5.6 C17.4 5.3 18.2 5.7 18.6 6.6 L19.7 9.1 C20.1 10 19.8 10.9 19 11.3 L6.8 15.2 C6 15.4 5.2 15 4.9 14.1 L4.1 12.3 C3.9 11.7 4 11.3 4.4 11.1 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M11.6 13.8 L8.5 19.8' />
      <path d='M12.6 13.5 L15.8 19.8' />
      <path d='M12.2 13.8 L12.2 19.2' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Timer(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='13.2' r='6.8' className={STUDIO_TINT.amber} />
      <path d='M9.6 3.7 C11.2 3.5 12.8 3.5 14.4 3.7' />
      <path d='M12 3.8 L12 6.3' />
      <path d='M17 8.2 L18.7 6.5' />
      <path d='M12 13.2 L14.8 10.4' strokeWidth='1.65' />
      <circle cx='12' cy='13.2' r='0.9' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}
