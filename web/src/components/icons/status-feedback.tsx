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

export function AlertCircle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.rose}
      />
      <path d='M12 8.1 C11.9 9.7 11.9 11.1 12 12.6' />
      <circle cx='12' cy='15.8' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function AlertTriangle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M10.4 5.2 C11.1 3.9 12.9 3.9 13.6 5.2 C16 9.3 18.2 13.4 20.1 17.2 C20.7 18.4 19.9 19.8 18.4 19.8 C14.1 20 9.9 20 5.6 19.8 C4.1 19.8 3.3 18.4 3.9 17.2 C5.8 13.4 8 9.3 10.4 5.2 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M12 9.4 C11.9 10.8 11.9 12.2 12 13.5' />
      <circle cx='12' cy='16.5' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function BadgeCheck(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M9.4 4.8 C10.6 3.5 13.4 3.5 14.6 4.8 C16.3 4.6 18.4 6 18.7 7.8 C20.2 9 20.6 11.5 19.6 13.3 C20.1 15.1 18.7 17.4 16.9 17.9 C15.9 19.6 13.5 20.3 11.7 19.5 C9.9 20.3 7.5 19.6 6.5 17.9 C4.7 17.4 3.3 15.1 3.8 13.3 C2.8 11.5 3.2 9 4.7 7.8 C5 6 7.1 4.6 9.4 4.8 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M8.8 12.2 C9.8 13.3 10.6 14.1 11.4 14.9 C12.9 13 14.3 11.3 15.8 9.6' />
    </StudioSvg>
  )
}

export function Ban(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.rose}
      />
      <path d='M6.4 6.4 C10.1 10.1 13.9 13.9 17.6 17.6' />
    </StudioSvg>
  )
}

export function CheckCircle2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M8.5 12.3 C9.6 13.5 10.5 14.4 11.3 15.2 C12.9 13.1 14.4 11.3 16 9.5' />
    </StudioSvg>
  )
}

export function Circle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4 C16.6 3.9 20.1 7.4 20 12 C20.1 16.6 16.6 20.1 12 20 C7.4 20.1 3.9 16.6 4 12 C3.9 7.4 7.4 3.9 12 4 Z'
        className={STUDIO_TINT.sky}
      />
    </StudioSvg>
  )
}

export function CircleDashed(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M10.1 4.2 C11.3 3.9 12.7 3.9 13.9 4.2' />
      <path d='M17.4 6.2 C18.3 7 19 8.1 19.5 9.3' />
      <path d='M19.8 13.4 C19.5 14.7 18.9 15.9 18 16.9' />
      <path d='M14.6 19.5 C13.4 19.9 12 20 10.7 19.8' />
      <path d='M6.9 18 C5.9 17.1 5.1 16 4.6 14.8' />
      <path d='M4.2 10.7 C4.4 9.4 5 8.1 5.9 7.1' />
    </StudioSvg>
  )
}

export function CircleHelp(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M9.4 9.4 C9.7 7.9 10.8 7.2 12.2 7.3 C13.6 7.4 14.5 8.3 14.5 9.6 C14.5 10.9 13.3 11.4 12.4 12 C12 12.3 11.9 12.8 12 13.4' />
      <circle cx='12' cy='16.3' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Construction(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.8 7.5 C3.9 6.4 4.7 5.8 6.1 5.8 L17.9 5.8 C19.3 5.8 20.1 6.4 20.2 7.5 C20.3 9.5 20.3 11.5 20.2 13.4 C20.1 14.5 19.3 15.1 17.9 15.1 L6.1 15.1 C4.7 15.1 3.9 14.5 3.8 13.4 C3.7 11.5 3.7 9.5 3.8 7.5 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M7.4 15.3 L7.4 20' />
      <path d='M16.6 15.3 L16.6 20' />
      <path d='M7.4 4 L7.4 5.7' />
      <path d='M16.6 4 L16.6 5.7' />
      <path d='M8.6 6 L5.2 14.8' strokeWidth='1.5' />
      <path d='M14 6 L10.6 14.8' strokeWidth='1.5' />
      <path d='M19 6.5 L16 14.8' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function DotIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='12' r='4.6' className={STUDIO_TINT.skySoft} />
      <circle cx='12' cy='12' r='2.4' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Flame(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12.3 3.7 C13.2 6.4 15.8 7.5 17.5 10.1 C19.1 12.5 18.8 16 16.5 18.2 C14.9 19.7 12.8 20.2 10.7 19.9 C7.5 19.5 5.4 16.9 5.5 13.7 C5.6 11.4 6.9 9.5 8.5 8.1 C8.5 9.5 9.2 10.5 10.2 10.8 C9.8 8.2 10.7 5.5 12.3 3.7 Z'
        className={STUDIO_TINT.amber}
      />
      <path
        d='M12 14.1 C13.1 15.1 13.7 16.4 13.2 17.8 C12.8 18.9 11.4 19.3 10.5 18.5 C9.6 17.7 9.9 16.1 11.1 15.1'
        className={STUDIO_TINT.amberAccent}
        strokeWidth='1.45'
      />
    </StudioSvg>
  )
}

export function HeartPulse(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 19.8 C7.4 16.7 4 13.4 4.1 9.5 C4.2 6.7 6.5 4.8 9 5.1 C10.4 5.3 11.4 6.2 12 7.3 C12.6 6.2 13.6 5.3 15 5.1 C17.5 4.8 19.8 6.7 19.9 9.5 C20 13.4 16.6 16.7 12 19.8 Z'
        className={STUDIO_TINT.pink}
      />
      <path
        d='M4.8 12.2 L8.3 12.2 L10 9.6 L12.3 14.6 L14.1 11.4 L15.6 12.2 L19.1 12.2'
        strokeWidth='1.55'
      />
    </StudioSvg>
  )
}

export function Info(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.sky}
      />
      <circle cx='12' cy='8.3' r='0.95' fill='currentColor' stroke='none' />
      <path d='M12 11.3 C11.9 12.9 11.9 14.4 12 16' />
    </StudioSvg>
  )
}

export function Lightbulb(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C15.7 3.8 18.3 6.5 18.2 9.9 C18.1 11.9 17 13.4 15.6 14.6 C15 15.2 14.7 15.8 14.6 16.6 L9.4 16.6 C9.3 15.8 9 15.2 8.4 14.6 C7 13.4 5.9 11.9 5.8 9.9 C5.7 6.5 8.3 3.8 12 3.8 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M9.6 19.2 C11.2 19.4 12.8 19.4 14.4 19.2' />
      <path d='M10.4 21.1 C11.4 21.3 12.6 21.3 13.6 21.1' strokeWidth='1.5' />
      <path d='M9.4 9.2 C9.8 7.8 10.9 7 12.2 6.9' strokeWidth='1.4' />
    </StudioSvg>
  )
}

export function Loader2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.skySoft} />
      <path d='M12 4.1 C16.3 4.1 19.8 7.6 19.8 12 C19.8 16.4 16.3 19.9 12 19.9 C8.4 19.9 5.4 17.5 4.4 14.1' />
      <circle
        cx='5.4'
        cy='9.2'
        r='1'
        fill='currentColor'
        stroke='none'
        opacity='0.55'
      />
    </StudioSvg>
  )
}

export function Sparkles(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M11.6 3.7 C12.4 8 15 10.6 19.3 11.4 C15 12.2 12.4 14.8 11.6 19.1 C10.8 14.8 8.2 12.2 3.9 11.4 C8.2 10.6 10.8 8 11.6 3.7 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M18.3 4.2 C18.5 5.4 19.1 6 20.3 6.2 C19.1 6.4 18.5 7 18.3 8.2 C18.1 7 17.5 6.4 16.3 6.2 C17.5 6 18.1 5.4 18.3 4.2 Z'
        className={STUDIO_TINT.amber}
        strokeWidth='1.35'
      />
      <circle
        cx='5.8'
        cy='18.1'
        r='1.05'
        className={STUDIO_TINT.sky}
        strokeWidth='1.35'
      />
    </StudioSvg>
  )
}

export function Target(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.rose}
      />
      <circle cx='12' cy='12' r='4.6' strokeWidth='1.55' />
      <circle cx='12' cy='12' r='1.6' className='fill-rose-400/45' />
    </StudioSvg>
  )
}

export function WifiOff(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.roseSoft} />
      <path d='M4.1 4.1 C9.4 9.4 14.6 14.6 19.9 19.9' />
      <path d='M10.4 7.1 C14 6.6 17.5 7.7 20.2 10.1' />
      <path d='M3.8 10.1 C4.8 9.2 5.9 8.5 7.1 8' />
      <path d='M13.6 11.2 C15.2 11.5 16.6 12.2 17.8 13.3' />
      <path d='M6.2 13.3 C7.4 12.2 8.7 11.5 10.2 11.2' />
      <path d='M8.8 16.1 C10.3 14.9 12.2 14.7 13.8 15.4' />
      <circle cx='12' cy='18.8' r='1.1' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function XCircle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.rose}
      />
      <path d='M9.3 9.3 C11.1 11.1 12.9 12.9 14.7 14.7' />
      <path d='M14.7 9.3 C12.9 11.1 11.1 12.9 9.3 14.7' />
    </StudioSvg>
  )
}

export function Zap(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M13.4 3.6 C10.4 7.2 7.5 10.6 5.1 13.4 C4.8 13.8 5.1 14.3 5.7 14.3 L11.1 14.3 L10.2 20.2 C10.1 20.6 10.6 20.8 10.9 20.4 C13.9 16.8 16.6 13.4 18.9 10.6 C19.2 10.2 18.9 9.7 18.3 9.7 L12.9 9.7 L13.8 3.9 C13.9 3.5 13.6 3.4 13.4 3.6 Z'
        className={STUDIO_TINT.amber}
      />
    </StudioSvg>
  )
}
