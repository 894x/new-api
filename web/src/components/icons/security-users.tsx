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
import { STUDIO_TINT, type StudioIconProps } from './types'

export function GraduationCapIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.4 9.8 C6.4 8.2 9.2 6.9 12 5.8 C14.8 6.9 17.6 8.2 20.6 9.8 C17.6 11.4 14.8 12.7 12 13.8 C9.2 12.7 6.4 11.4 3.4 9.8 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M6.6 11.5 L6.6 15.8 C8.3 17.4 10.1 18.2 12 18.2 C13.9 18.2 15.7 17.4 17.4 15.8 L17.4 11.5' />
      <path d='M20.2 10.1 L20.2 15.4' />
    </StudioSvg>
  )
}

export function HeartHandshake(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 19.8 C7.4 16.7 4 13.4 4.1 9.5 C4.2 6.7 6.5 4.8 9 5.1 C10.4 5.3 11.4 6.2 12 7.3 C12.6 6.2 13.6 5.3 15 5.1 C17.5 4.8 19.8 6.7 19.9 9.5 C20 13.4 16.6 16.7 12 19.8 Z'
        className={STUDIO_TINT.pink}
      />
      <path
        d='M8.4 12.1 L10.7 14.2 C11.3 14.8 12.4 14.8 13.1 14.1 L15.6 11.7'
        strokeWidth='1.55'
      />
      <path
        d='M12 7.5 L9.8 9.6 C9.1 10.3 9.1 11.3 9.8 11.9 C10.5 12.5 11.5 12.4 12.1 11.8 L13.4 10.5 L15.6 12.4'
        strokeWidth='1.45'
      />
    </StudioSvg>
  )
}

export function Key(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='8.4' cy='15.6' r='4.2' className={STUDIO_TINT.amber} />
      <path d='M11.6 12.4 L19.4 4.6' />
      <path d='M16.5 7.5 L19 10' />
      <path d='M18.3 5.7 L20.4 7.8' />
      <circle cx='7.6' cy='16.4' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function KeyRound(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M8.2 11.4 C10.7 11.4 12.6 13.3 12.6 15.8 C12.6 18.3 10.7 20.2 8.2 20.2 C5.7 20.2 3.8 18.3 3.8 15.8 C3.8 13.3 5.7 11.4 8.2 11.4 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M11.4 12.6 L19.2 4.8' />
      <path d='M15.8 8.2 L18.3 10.7' />
      <path d='M18.1 5.9 L20.1 7.9' />
      <circle
        cx='7.8'
        cy='16.2'
        r='1.1'
        className={STUDIO_TINT.amberAccent}
        strokeWidth='1.4'
      />
    </StudioSvg>
  )
}

export function LockKeyhole(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.3 11.5 C5.4 10.3 6.2 9.7 7.7 9.7 L16.3 9.7 C17.8 9.7 18.6 10.3 18.7 11.5 C18.9 13.9 18.9 16.2 18.7 18.4 C18.6 19.6 17.7 20.2 16.2 20.3 L7.8 20.3 C6.3 20.2 5.4 19.6 5.3 18.4 C5.1 16.2 5.1 13.9 5.3 11.5 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M8.2 9.6 L8.2 7.4 C8.2 5.2 9.8 3.8 12 3.8 C14.2 3.8 15.8 5.2 15.8 7.4 L15.8 9.6' />
      <circle cx='12' cy='14.2' r='1.2' fill='currentColor' stroke='none' />
      <path d='M12 15.4 L12 17.4' strokeWidth='1.6' />
    </StudioSvg>
  )
}

export function Settings(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M10.4 4.2 C11.4 3.8 12.6 3.8 13.6 4.2 L14.4 6 C15.2 6.2 15.9 6.6 16.6 7.1 L18.4 6.5 C19.3 7.2 19.8 8.2 19.9 9.4 L18.6 10.9 C18.8 11.6 18.8 12.4 18.6 13.1 L19.9 14.6 C19.8 15.8 19.3 16.8 18.4 17.5 L16.6 16.9 C15.9 17.4 15.2 17.8 14.4 18 L13.6 19.8 C12.6 20.2 11.4 20.2 10.4 19.8 L9.6 18 C8.8 17.8 8.1 17.4 7.4 16.9 L5.6 17.5 C4.7 16.8 4.2 15.8 4.1 14.6 L5.4 13.1 C5.2 12.4 5.2 11.6 5.4 10.9 L4.1 9.4 C4.2 8.2 4.7 7.2 5.6 6.5 L7.4 7.1 C8.1 6.6 8.8 6.2 9.6 6 Z'
        className={STUDIO_TINT.teal}
      />
      <circle cx='12' cy='12' r='2.8' />
    </StudioSvg>
  )
}

export function Settings2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d='M4.2 7.4 L13.8 7.4' />
      <path d='M10.2 16.6 L19.8 16.6' />
      <circle cx='16.7' cy='7.4' r='2.8' className={STUDIO_TINT.teal} />
      <circle cx='7.3' cy='16.6' r='2.8' className={STUDIO_TINT.sky} />
    </StudioSvg>
  )
}

export function Shield(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C14.6 5.1 17.2 5.7 19.5 6.1 C19.6 10.8 18.5 14.8 15.6 17.8 C14.4 19 13.2 19.8 12 20.3 C10.8 19.8 9.6 19 8.4 17.8 C5.5 14.8 4.4 10.8 4.5 6.1 C6.8 5.7 9.4 5.1 12 3.8 Z'
        className={STUDIO_TINT.sky}
      />
    </StudioSvg>
  )
}

export function ShieldAlert(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C14.6 5.1 17.2 5.7 19.5 6.1 C19.6 10.8 18.5 14.8 15.6 17.8 C14.4 19 13.2 19.8 12 20.3 C10.8 19.8 9.6 19 8.4 17.8 C5.5 14.8 4.4 10.8 4.5 6.1 C6.8 5.7 9.4 5.1 12 3.8 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M12 8.4 C11.9 10 11.9 11.4 12 12.8' />
      <circle cx='12' cy='15.8' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function ShieldCheck(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C14.6 5.1 17.2 5.7 19.5 6.1 C19.6 10.8 18.5 14.8 15.6 17.8 C14.4 19 13.2 19.8 12 20.3 C10.8 19.8 9.6 19 8.4 17.8 C5.5 14.8 4.4 10.8 4.5 6.1 C6.8 5.7 9.4 5.1 12 3.8 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M8.8 12.2 C9.8 13.2 10.6 14 11.4 14.8 C12.9 13 14.2 11.3 15.7 9.6' />
    </StudioSvg>
  )
}

export function User(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='8.2' r='3.6' className={STUDIO_TINT.sky} />
      <path
        d='M5.2 19.5 C5.4 16.2 8.2 14.2 12 14.2 C15.8 14.2 18.6 16.2 18.8 19.5 C14.4 20.1 9.6 20.1 5.2 19.5 Z'
        className={STUDIO_TINT.sky}
      />
    </StudioSvg>
  )
}

export function UserCog(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='9.6' cy='8.2' r='3.5' className={STUDIO_TINT.indigo} />
      <path d='M3.8 19.6 C4 16.4 6.4 14.5 9.6 14.5 C10.6 14.5 11.5 14.7 12.3 15.1' />
      <circle cx='17.2' cy='16.6' r='2.3' className={STUDIO_TINT.teal} />
      <path d='M17.2 13.2 L17.2 14.1' strokeWidth='1.5' />
      <path d='M17.2 19.1 L17.2 20' strokeWidth='1.5' />
      <path d='M13.8 16.6 L14.7 16.6' strokeWidth='1.5' />
      <path d='M19.7 16.6 L20.6 16.6' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function UserRound(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='8.3' r='4' className={STUDIO_TINT.pink} />
      <path
        d='M4.8 19.6 C5.3 16.4 8.3 14.6 12 14.6 C15.7 14.6 18.7 16.4 19.2 19.6 C14.5 20.1 9.5 20.1 4.8 19.6 Z'
        className={STUDIO_TINT.pink}
      />
    </StudioSvg>
  )
}

export function Users(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='9.2' cy='8.3' r='3.3' className={STUDIO_TINT.sky} />
      <path
        d='M3.7 19.4 C3.9 16.4 6.2 14.6 9.2 14.6 C12.2 14.6 14.5 16.4 14.7 19.4 C11 19.9 7.4 19.9 3.7 19.4 Z'
        className={STUDIO_TINT.sky}
      />
      <circle cx='16.4' cy='9.2' r='2.5' className={STUDIO_TINT.violet} />
      <path d='M15.8 14.7 C18.3 15 20.1 16.6 20.3 19.2' />
    </StudioSvg>
  )
}

export function Wrench(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M14.7 6.3 C16.2 4.8 18.6 4.7 20.2 5.9 L17.4 8.7 L19.4 10.7 L21 9.1 C21.5 10.9 20.9 13 19.4 14.3 C17.9 15.6 15.8 15.9 14 15.1 L7.6 20.4 C6.6 21.1 5.2 21 4.4 20.2 C3.6 19.4 3.5 18 4.2 17 L9.5 10.6 C8.7 8.8 9 6.7 10.3 5.2 C11.6 3.7 13.7 3.1 15.5 3.6'
        className={STUDIO_TINT.tealSoft}
      />
      <path d='M15 6.4 C16.3 5 18.2 4.6 19.7 5.3 L16.8 8.2 L18.8 10.2 L20.6 8.4 C21.1 10.2 20.5 12.2 19 13.4 C17.6 14.6 15.7 14.9 14.1 14.2 L7.6 19.8 C6.7 20.5 5.4 20.4 4.6 19.6 C3.8 18.8 3.7 17.5 4.4 16.6 L10 10.1 C9.3 8.5 9.6 6.6 10.8 5.2 C11.9 3.9 13.8 3.4 15.4 3.8 L13.1 6.1' />
    </StudioSvg>
  )
}
