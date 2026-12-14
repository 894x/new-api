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
import {
  PUDDLE_ROUND,
  PUDDLE_SM,
  STUDIO_TINT,
  type StudioIconProps,
} from './types'

export function Check(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.emeraldSoft} />
      <path d='M5.3 12.4 C7.1 14.3 8.5 15.8 9.9 17.3 C12.8 13.7 15.7 10.2 19 6.9' />
    </StudioSvg>
  )
}

export function CheckSquare(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.8 6.4 C4.9 5 5.8 4.3 7.4 4.3 C10.4 4.2 13.6 4.2 16.6 4.3 C18.2 4.4 19.1 5.1 19.2 6.5 C19.4 9.9 19.4 14.1 19.2 17.5 C19.1 18.9 18.2 19.6 16.6 19.7 C13.6 19.8 10.4 19.8 7.4 19.7 C5.8 19.6 4.9 18.9 4.8 17.5 C4.6 14.1 4.6 9.9 4.8 6.4 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M8.4 12.3 C9.5 13.5 10.4 14.5 11.3 15.4 C13.1 13.1 14.7 11.1 16.4 9.2' />
    </StudioSvg>
  )
}

export function Copy(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M9.4 9.5 C9.5 8.4 10.3 7.8 11.7 7.8 L17.4 7.8 C18.8 7.9 19.5 8.6 19.6 10 C19.7 12.6 19.7 15.2 19.6 17.7 C19.5 19.1 18.7 19.7 17.3 19.8 L11.7 19.8 C10.3 19.7 9.5 19 9.4 17.7 C9.3 15.1 9.3 12.2 9.4 9.5 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M6.4 15.7 C5.2 15.6 4.5 14.8 4.4 13.4 C4.3 10.9 4.3 8.4 4.4 6 C4.5 4.7 5.3 4.1 6.7 4.1 L12.4 4.1 C13.7 4.1 14.5 4.8 14.6 6' />
    </StudioSvg>
  )
}

export function Download(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.8 14.6 L19.2 14.6 L19.1 17.6 C19 19 18 19.7 16.5 19.8 L7.5 19.8 C6 19.7 5 19 4.9 17.6 Z'
        className={STUDIO_TINT.skySoft}
      />
      <path d='M12 4.3 C11.9 8 11.9 11.4 12 14.7' />
      <path d='M7.8 10.8 C9.2 12.3 10.6 13.6 12 14.9 C13.4 13.6 14.8 12.3 16.2 10.8' />
      <path d='M4.8 14.8 C4.8 16.2 4.8 17.3 5 18.1 C5.3 19.1 6.2 19.7 7.6 19.7 C10.5 19.8 13.5 19.8 16.4 19.7 C17.8 19.7 18.7 19.1 19 18.1 C19.2 17.3 19.2 16.2 19.2 14.8' />
    </StudioSvg>
  )
}

export function Eraser(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M13.2 5.2 C14.2 4.3 15.6 4.3 16.6 5.2 L19.4 8 C20.3 9 20.3 10.4 19.4 11.4 L11.8 19 C11.2 19.5 10.4 19.7 9.4 19.7 L7.2 19.7 L4.6 17.1 C3.7 16.1 3.7 14.7 4.6 13.7 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M9.3 9.2 C11.2 11.1 13.1 13 15 14.9' strokeWidth='1.55' />
      <path d='M12 19.7 C14.6 19.6 17.2 19.6 19.6 19.7' />
    </StudioSvg>
  )
}

export function Eye(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.3 12 C5.2 7.8 8.3 5.8 12 5.8 C15.7 5.8 18.8 7.8 20.7 12 C18.8 16.2 15.7 18.2 12 18.2 C8.3 18.2 5.2 16.2 3.3 12 Z'
        className={STUDIO_TINT.sky}
      />
      <circle cx='12' cy='12' r='2.8' className='fill-sky-400/35' />
      <circle cx='11.2' cy='11.2' r='0.6' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function EyeOff(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 12 C6 8.3 8.8 6.4 12 6.4 C15.2 6.4 18 8.3 19.8 12 C18 15.7 15.2 17.6 12 17.6 C8.8 17.6 6 15.7 4.2 12 Z'
        className={STUDIO_TINT.roseSoft}
      />
      <path d='M10 6.3 C10.7 6 11.3 5.9 12 5.9 C15.6 5.9 18.6 7.9 20.5 12 C19.8 13.5 18.9 14.8 17.8 15.7' />
      <path d='M14.3 17.6 C13.5 17.9 12.8 18.1 12 18.1 C8.4 18.1 5.4 16.1 3.5 12 C4.3 10.3 5.3 9 6.6 8' />
      <path d='M9.9 10.1 C9.2 11.1 9.3 12.7 10.3 13.7 C11.3 14.7 12.9 14.8 13.9 14.1' />
      <path d='M4.2 4.2 C9.4 9.4 14.6 14.6 19.8 19.8' />
    </StudioSvg>
  )
}

export function Filter(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.1 5.2 C4.3 4.5 5 4.2 6.3 4.2 L17.7 4.2 C19 4.2 19.7 4.5 19.9 5.2 C19.9 5.9 19.4 6.7 18.5 7.7 L14.1 12.6 L14 17.7 C13.9 18.6 13.4 19.1 12.6 19.4 L10.7 20 C10.1 20.1 9.8 19.6 9.8 18.8 L9.8 12.6 L5.5 7.7 C4.6 6.7 4.1 5.9 4.1 5.2 Z'
        className={STUDIO_TINT.teal}
      />
    </StudioSvg>
  )
}

export function GripHorizontal(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 9.6 C4.7 7.6 6.2 6.9 9.2 6.9 L14.8 6.9 C17.8 6.9 19.3 7.6 19.4 9.6 L19.4 14.4 C19.3 16.4 17.8 17.1 14.8 17.1 L9.2 17.1 C6.2 17.1 4.7 16.4 4.6 14.4 Z'
        className={STUDIO_TINT.indigoSoft}
      />
      <circle cx='7.5' cy='9.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='12' cy='9.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='16.5' cy='9.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='7.5' cy='14.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='12' cy='14.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='16.5' cy='14.5' r='1.15' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function GripVertical(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.9 6.4 C7 4.8 8.2 4.2 10.2 4.2 L13.8 4.2 C15.8 4.2 17 4.8 17.1 6.4 L17.1 17.6 C17 19.2 15.8 19.8 13.8 19.8 L10.2 19.8 C8.2 19.8 7 19.2 6.9 17.6 Z'
        className={STUDIO_TINT.indigoSoft}
      />
      <circle cx='9.5' cy='7.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='14.5' cy='7.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='9.5' cy='12' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='14.5' cy='12' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='9.5' cy='16.5' r='1.15' fill='currentColor' stroke='none' />
      <circle cx='14.5' cy='16.5' r='1.15' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function LogIn(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M13.5 4.4 L17.6 4.4 C18.9 4.5 19.6 5.3 19.7 6.8 L19.7 17.2 C19.6 18.7 18.9 19.5 17.6 19.6 L13.5 19.6 Z'
        className={STUDIO_TINT.emeraldSoft}
      />
      <path d='M14.4 4.5 C15.8 4.4 17 4.4 17.8 4.5 C19 4.7 19.6 5.5 19.7 6.9 C19.8 10.3 19.8 13.7 19.7 17.1 C19.6 18.5 19 19.3 17.8 19.5 C17 19.6 15.8 19.6 14.4 19.5' />
      <path d='M4.2 12 C7.8 11.9 11.4 11.9 14.8 12' />
      <path d='M10.8 7.8 C12.2 9.2 13.6 10.6 15 12 C13.6 13.4 12.2 14.8 10.8 16.2' />
    </StudioSvg>
  )
}

export function LogOut(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.8 C4.5 5.3 5.2 4.5 6.5 4.4 L10.4 4.4 L10.4 19.6 L6.5 19.6 C5.2 19.5 4.5 18.7 4.4 17.2 Z'
        className={STUDIO_TINT.roseSoft}
      />
      <path d='M9.6 4.5 C8.2 4.4 7 4.4 6.2 4.5 C5 4.7 4.4 5.5 4.3 6.9 C4.2 10.3 4.2 13.7 4.3 17.1 C4.4 18.5 5 19.3 6.2 19.5 C7 19.6 8.2 19.6 9.6 19.5' />
      <path d='M9.2 12 C12.8 11.9 16.4 11.9 19.8 12' />
      <path d='M15.8 7.8 C17.2 9.2 18.6 10.6 20 12 C18.6 13.4 17.2 14.8 15.8 16.2' />
    </StudioSvg>
  )
}

export function Maximize2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.skySoft} />
      <path d='M14.5 4.7 C16.2 4.6 17.8 4.6 19.3 4.7 C19.4 6.2 19.4 7.8 19.3 9.5' />
      <path d='M19.2 4.8 C17.3 6.7 15.5 8.5 13.8 10.2' />
      <path d='M9.5 19.3 C7.8 19.4 6.2 19.4 4.7 19.3 C4.6 17.8 4.6 16.2 4.7 14.5' />
      <path d='M4.8 19.2 C6.7 17.3 8.5 15.5 10.2 13.8' />
    </StudioSvg>
  )
}

export function Minimize2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.skySoft} />
      <path d='M14.2 5.4 C14.1 7 14.1 8.5 14.2 9.8 C15.5 9.9 17 9.9 18.6 9.8' />
      <path d='M19.4 4.6 C17.6 6.4 15.9 8.1 14.2 9.8' />
      <path d='M5.4 14.2 C7 14.1 8.5 14.1 9.8 14.2 C9.9 15.5 9.9 17 9.8 18.6' />
      <path d='M4.6 19.4 C6.4 17.6 8.1 15.9 9.8 14.2' />
    </StudioSvg>
  )
}

export function Minus(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.roseSoft} />
      <path d='M5.6 12 C9.8 11.8 14.2 11.8 18.4 12' />
    </StudioSvg>
  )
}

export function MoreHorizontal(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 12 C4.5 9.6 6.6 8.4 12 8.4 C17.4 8.4 19.5 9.6 19.6 12 C19.5 14.4 17.4 15.6 12 15.6 C6.6 15.6 4.5 14.4 4.4 12 Z'
        className={STUDIO_TINT.indigoSoft}
      />
      <circle cx='6.8' cy='12' r='1.3' fill='currentColor' stroke='none' />
      <circle cx='12' cy='12' r='1.3' fill='currentColor' stroke='none' />
      <circle cx='17.2' cy='12' r='1.3' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Pencil(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M15.6 4.6 C16.5 3.8 17.8 3.9 18.7 4.8 L19.2 5.3 C20.1 6.2 20.2 7.5 19.4 8.4 L9.2 18.6 L4.6 19.6 L5.6 14.9 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M13.6 6.7 C15 8 16.2 9.2 17.4 10.4' strokeWidth='1.5' />
      <path d='M5.7 15.1 C6.9 16.2 7.9 17.2 8.9 18.3' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function Plus(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.emeraldSoft} />
      <path d='M12 5.4 C11.9 9.8 11.9 14.2 12 18.6' />
      <path d='M5.4 12 C9.8 11.9 14.2 11.9 18.6 12' />
    </StudioSvg>
  )
}

export function PlusCircle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M12 8.3 C11.9 10.7 11.9 13.3 12 15.7' />
      <path d='M8.3 12 C10.7 11.9 13.3 11.9 15.7 12' />
    </StudioSvg>
  )
}

export function Power(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M12 3.8 C11.9 6.6 11.9 9.2 12 11.8' />
      <path d='M7.2 6.8 C5.3 8.3 4.3 10.5 4.4 13 C4.6 17 7.9 20 12 20 C16.1 20 19.4 17 19.6 13 C19.7 10.5 18.7 8.3 16.8 6.8' />
    </StudioSvg>
  )
}

export function PowerOff(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.roseSoft} />
      <path d='M12 3.8 C11.9 5.6 11.9 7.1 12 8.4' />
      <path d='M17.3 7.2 C18.8 8.6 19.6 10.6 19.6 12.8 C19.6 13.8 19.4 14.7 19 15.5' />
      <path d='M16.1 18.6 C14.9 19.5 13.5 20 12 20 C7.9 20 4.6 17 4.4 13 C4.3 11.1 4.9 9.3 6.1 7.9' />
      <path d='M4.1 4.1 C9.4 9.4 14.6 14.6 19.9 19.9' />
    </StudioSvg>
  )
}

export function Save(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.8 6.1 C4.9 4.9 5.7 4.2 7.2 4.2 L15.5 4.2 C16.4 4.3 17.1 4.7 17.8 5.4 L19.1 6.9 C19.6 7.5 19.8 8.2 19.8 9.2 L19.8 17.4 C19.7 18.9 18.8 19.7 17.3 19.8 L7 19.8 C5.5 19.7 4.7 18.9 4.6 17.4 C4.5 13.6 4.6 9.8 4.8 6.1 Z'
        className={STUDIO_TINT.indigo}
      />
      <path
        d='M8.1 4.3 L8.1 8.8 C8.1 9.5 8.6 9.9 9.4 9.9 L14.4 9.9 C15.2 9.9 15.6 9.4 15.6 8.7 L15.6 4.3'
        strokeWidth='1.55'
      />
      <path
        d='M7.8 19.6 L7.8 14.5 C7.9 13.7 8.5 13.2 9.5 13.2 L14.5 13.2 C15.5 13.2 16.1 13.7 16.2 14.5 L16.2 19.6'
        strokeWidth='1.55'
      />
    </StudioSvg>
  )
}

export function Scissors(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='6.8' cy='6.8' r='2.7' className={STUDIO_TINT.rose} />
      <circle cx='6.8' cy='17.2' r='2.7' className={STUDIO_TINT.rose} />
      <path d='M9 8.7 C12.4 11.4 15.8 14.1 19.4 16.8' />
      <path d='M9 15.3 C12.4 12.6 15.8 9.9 19.4 7.2' />
    </StudioSvg>
  )
}

export function Search(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M10.8 4.2 C14.6 4.1 17.5 7 17.4 10.8 C17.5 14.6 14.6 17.5 10.8 17.4 C7 17.5 4.1 14.6 4.2 10.8 C4.1 7 7 4.1 10.8 4.2 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M15.7 15.7 C17.2 17.2 18.6 18.6 19.9 19.9' />
      <path d='M7.8 8.4 C8.6 7.4 9.7 7 10.9 7' strokeWidth='1.4' />
    </StudioSvg>
  )
}

export function SearchCheck(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M10.8 4.2 C14.6 4.1 17.5 7 17.4 10.8 C17.5 14.6 14.6 17.5 10.8 17.4 C7 17.5 4.1 14.6 4.2 10.8 C4.1 7 7 4.1 10.8 4.2 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M15.7 15.7 C17.2 17.2 18.6 18.6 19.9 19.9' />
      <path
        d='M8.1 11 C8.9 11.9 9.6 12.6 10.2 13.2 C11.4 11.7 12.6 10.3 13.9 9'
        strokeWidth='1.55'
      />
    </StudioSvg>
  )
}

export function Send(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 10.8 C9.4 8.5 14.5 6.4 19.6 4.4 C17.6 9.5 15.5 14.6 13.2 19.8 C12 17.2 11 15 10.3 13.7 C9 13 6.8 12 4.2 10.8 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M10.4 13.6 C13.4 10.6 16.4 7.6 19.4 4.6' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Share2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='17.4' cy='6.2' r='2.6' className={STUDIO_TINT.violet} />
      <circle cx='6.6' cy='12' r='2.6' className={STUDIO_TINT.violet} />
      <circle cx='17.4' cy='17.8' r='2.6' className={STUDIO_TINT.violet} />
      <path d='M9 10.8 C11.1 9.6 13.1 8.5 15.1 7.4' />
      <path d='M9 13.2 C11.1 14.4 13.1 15.5 15.1 16.6' />
    </StudioSvg>
  )
}

export function Trash2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.3 7.4 L17.7 7.4 L17 17.8 C16.9 19.2 16 20 14.5 20.1 L9.5 20.1 C8 20 7.1 19.2 7 17.8 Z'
        className={STUDIO_TINT.rose}
      />
      <path d='M4.4 7.2 C9.4 7 14.6 7 19.6 7.2' />
      <path d='M9.1 7 C9.2 5.4 9.7 4.4 10.9 4.3 L13.1 4.3 C14.3 4.4 14.8 5.4 14.9 7' />
      <path d='M10.1 11 C10 13.1 10.1 15 10.2 16.8' strokeWidth='1.55' />
      <path d='M13.9 11 C14 13.1 13.9 15 13.8 16.8' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Upload(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.8 14.6 L19.2 14.6 L19.1 17.6 C19 19 18 19.7 16.5 19.8 L7.5 19.8 C6 19.7 5 19 4.9 17.6 Z'
        className={STUDIO_TINT.emeraldSoft}
      />
      <path d='M12 14.8 C11.9 11.2 11.9 7.8 12 4.5' />
      <path d='M7.8 8.4 C9.2 6.9 10.6 5.6 12 4.3 C13.4 5.6 14.8 6.9 16.2 8.4' />
      <path d='M4.8 14.8 C4.8 16.2 4.8 17.3 5 18.1 C5.3 19.1 6.2 19.7 7.6 19.7 C10.5 19.8 13.5 19.8 16.4 19.7 C17.8 19.7 18.7 19.1 19 18.1 C19.2 17.3 19.2 16.2 19.2 14.8' />
    </StudioSvg>
  )
}

export function X(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_SM} className={STUDIO_TINT.roseSoft} />
      <path d='M6.6 6.6 C10.2 10.2 13.8 13.8 17.4 17.4' />
      <path d='M17.4 6.6 C13.8 10.2 10.2 13.8 6.6 17.4' />
    </StudioSvg>
  )
}

export function ZoomIn(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M10.8 4.2 C14.6 4.1 17.5 7 17.4 10.8 C17.5 14.6 14.6 17.5 10.8 17.4 C7 17.5 4.1 14.6 4.2 10.8 C4.1 7 7 4.1 10.8 4.2 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M15.7 15.7 C17.2 17.2 18.6 18.6 19.9 19.9' />
      <path d='M10.8 8.2 C10.7 9.9 10.7 11.7 10.8 13.4' strokeWidth='1.55' />
      <path d='M8.2 10.8 C9.9 10.7 11.7 10.7 13.4 10.8' strokeWidth='1.55' />
    </StudioSvg>
  )
}
