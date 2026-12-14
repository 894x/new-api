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

export function Box(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C14.6 4.9 17 6.2 19.3 7.6 C19.5 10.6 19.5 13.5 19.3 16.4 C17 17.8 14.6 19.1 12 20.2 C9.4 19.1 7 17.8 4.7 16.4 C4.5 13.5 4.5 10.6 4.7 7.6 C7 6.2 9.4 4.9 12 3.8 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M4.9 7.8 C7.3 9.2 9.6 10.6 12 11.9 C14.4 10.6 16.7 9.2 19.1 7.8' />
      <path d='M12 11.9 C11.9 14.7 11.9 17.4 12 20' />
    </StudioSvg>
  )
}

export function Boxes(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.6 L16.2 5.9 L16.2 10.5 L12 12.6 L7.8 10.5 L7.8 5.9 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M7.8 11.6 L12 13.8 L12 18.4 L7.8 20.5 L3.7 18.4 L3.7 13.8 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M16.2 11.6 L20.3 13.8 L20.3 18.4 L16.2 20.5 L12 18.4 L12 13.8 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M8 6 L12 8.1 L16 6' strokeWidth='1.45' />
      <path d='M12 8.1 L12 12.4' strokeWidth='1.45' />
      <path d='M3.9 13.9 L7.8 15.9 L11.8 13.9' strokeWidth='1.45' />
      <path d='M7.8 15.9 L7.8 20.3' strokeWidth='1.45' />
      <path d='M12.2 13.9 L16.2 15.9 L20.1 13.9' strokeWidth='1.45' />
      <path d='M16.2 15.9 L16.2 20.3' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function Grid2X2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.5 6.3 C4.6 5 5.4 4.3 6.9 4.3 L9.4 4.3 C10.4 4.4 10.9 5 11 6.1 L11 9.4 C10.9 10.4 10.3 10.9 9.3 11 L6.4 11 C5.1 10.9 4.5 10.2 4.5 8.9 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M13 6.1 C13.1 5 13.7 4.4 14.7 4.3 L17.3 4.3 C18.7 4.4 19.4 5.1 19.5 6.4 L19.5 9.1 C19.4 10.3 18.7 10.9 17.5 11 L14.7 11 C13.7 10.9 13.1 10.4 13 9.4 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M4.5 14.9 C4.6 13.7 5.2 13.1 6.4 13 L9.3 13 C10.3 13.1 10.9 13.6 11 14.6 L11 17.9 C10.9 19 10.3 19.6 9.3 19.7 L6.9 19.7 C5.4 19.7 4.6 19 4.5 17.7 Z'
        className={STUDIO_TINT.teal}
      />
      <path
        d='M13 14.6 C13.1 13.6 13.7 13.1 14.7 13 L17.5 13 C18.7 13.1 19.4 13.7 19.5 14.9 L19.5 17.6 C19.4 18.9 18.7 19.6 17.3 19.7 L14.7 19.7 C13.7 19.6 13.1 19 13 17.9 Z'
        className={STUDIO_TINT.indigo}
      />
    </StudioSvg>
  )
}

export function Layers(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4.1 C14.8 5.4 17.4 6.8 19.8 8.3 C17.4 9.8 14.8 11.2 12 12.5 C9.2 11.2 6.6 9.8 4.2 8.3 C6.6 6.8 9.2 5.4 12 4.1 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M4.3 12.4 C6.7 13.9 9.3 15.2 12 16.4 C14.7 15.2 17.3 13.9 19.7 12.4' />
      <path d='M4.3 16.3 C6.7 17.8 9.3 19.1 12 20.3 C14.7 19.1 17.3 17.8 19.7 16.3' />
    </StudioSvg>
  )
}

export function Layers3(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.7 C14.8 5 17.3 6.3 19.6 7.7 C17.3 9.1 14.8 10.4 12 11.6 C9.2 10.4 6.7 9.1 4.4 7.7 C6.7 6.3 9.2 5 12 3.7 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M4.4 11.9 C6.8 13.3 9.3 14.6 12 15.8 C14.7 14.6 17.2 13.3 19.6 11.9' />
      <path d='M4.4 16.1 C6.8 17.5 9.3 18.8 12 20 C14.7 18.8 17.2 17.5 19.6 16.1' />
    </StudioSvg>
  )
}

export function Layout(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.2 C4.5 4.8 5.5 4.1 7.2 4.1 C10.5 4 13.7 4 16.8 4.1 C18.5 4.2 19.5 5 19.6 6.4 C19.8 9.8 19.8 14.2 19.6 17.6 C19.5 19 18.5 19.8 16.8 19.9 C13.7 20 10.5 20 7.2 19.9 C5.5 19.8 4.5 19 4.4 17.6 C4.2 14.2 4.2 9.8 4.4 6.2 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M4.4 9.3 C9.5 9.1 14.5 9.1 19.6 9.3' />
      <path d='M9.4 9.3 C9.3 12.8 9.3 16.3 9.4 19.8' />
    </StudioSvg>
  )
}

export function LayoutDashboard(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 5.9 C4.5 4.8 5.2 4.2 6.6 4.2 L9.4 4.2 C10.4 4.3 10.9 4.8 11 5.8 L11 11.4 C10.9 12.4 10.4 12.9 9.4 13 L6.3 13 C5.1 12.9 4.5 12.3 4.4 11.2 Z'
        className={STUDIO_TINT.indigo}
      />
      <path
        d='M13.2 5.8 C13.3 4.8 13.8 4.3 14.8 4.2 L17.6 4.2 C18.8 4.3 19.5 4.9 19.6 6 L19.6 8.3 C19.5 9.4 18.9 9.9 17.8 10 L14.8 10 C13.8 9.9 13.3 9.4 13.2 8.4 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M13.2 13.5 C13.3 12.5 13.8 12 14.8 11.9 L17.8 11.9 C18.9 12 19.5 12.6 19.6 13.6 L19.6 18 C19.5 19.1 18.8 19.7 17.6 19.8 L14.8 19.8 C13.8 19.7 13.3 19.2 13.2 18.2 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M4.4 16.4 C4.5 15.4 5.1 14.9 6.3 14.8 L9.4 14.8 C10.4 14.9 10.9 15.4 11 16.4 L11 18.2 C10.9 19.2 10.4 19.7 9.4 19.8 L6.6 19.8 C5.2 19.8 4.5 19.2 4.4 18.1 Z'
        className={STUDIO_TINT.emerald}
      />
    </StudioSvg>
  )
}

export function List(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <circle cx='5.5' cy='7' r='1.05' fill='currentColor' stroke='none' />
      <circle cx='5.5' cy='12' r='1.05' fill='currentColor' stroke='none' />
      <circle cx='5.5' cy='17' r='1.05' fill='currentColor' stroke='none' />
      <path d='M9 7 C12.4 6.8 15.8 6.8 19.2 7' />
      <path d='M9 12 C12.4 11.9 15.8 11.9 19.2 12' />
      <path d='M9 17 C12.4 17.1 15.8 17.1 19.2 17' />
    </StudioSvg>
  )
}

export function ListChecks(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M4.2 7.2 L5.9 8.9 L8.9 5.5' strokeWidth='1.65' />
      <path d='M4.2 12.6 L5.9 14.3 L8.9 10.9' strokeWidth='1.65' />
      <path d='M4.2 18 L5.9 19.7 L8.9 16.3' strokeWidth='1.65' />
      <path d='M12 7.2 C14.5 7 17.1 7 19.6 7.2' />
      <path d='M12 12.6 C14.5 12.5 17.1 12.5 19.6 12.6' />
      <path d='M12 18 C14.5 18.1 17.1 18.1 19.6 18' />
    </StudioSvg>
  )
}

export function ListCollapse(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.skySoft} />
      <path
        d='M4.4 6.4 C5.4 7.3 6.2 8.1 7 8.9 C7.8 8.1 8.6 7.3 9.6 6.4'
        strokeWidth='1.6'
      />
      <path
        d='M4.4 17.6 C5.4 16.7 6.2 15.9 7 15.1 C7.8 15.9 8.6 16.7 9.6 17.6'
        strokeWidth='1.6'
      />
      <path d='M12.2 7.2 C14.8 7 17.2 7 19.6 7.2' />
      <path d='M12.2 12 C14.8 11.9 17.2 11.9 19.6 12' />
      <path d='M12.2 16.8 C14.8 17 17.2 17 19.6 16.8' />
    </StudioSvg>
  )
}

export function ListFilter(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M4.2 6.8 C9.4 6.6 14.6 6.6 19.8 6.8' />
      <path d='M6.8 12 C10.3 11.8 13.7 11.8 17.2 12' />
      <path d='M9.6 17.2 C11.2 17.1 12.8 17.1 14.4 17.2' />
    </StudioSvg>
  )
}

export function ListOrdered(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M5 6.4 L6.4 5.2 L6.4 9.2' strokeWidth='1.5' />
      <path
        d='M4.6 15.2 C4.8 14.1 6.7 14 6.8 15.2 C6.9 16.2 4.6 17.1 4.6 18.2 L7.1 18.2'
        strokeWidth='1.5'
      />
      <path d='M10.4 7 C13.5 6.8 16.6 6.8 19.6 7' />
      <path d='M10.4 12 C13.5 11.9 16.6 11.9 19.6 12' />
      <path d='M10.4 17 C13.5 17.1 16.6 17.1 19.6 17' />
    </StudioSvg>
  )
}

export function ListPlus(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M4.6 6.8 C9.4 6.6 14.4 6.6 19.2 6.8' />
      <path d='M4.6 11.8 C8.8 11.7 13 11.7 17.2 11.8' />
      <path d='M4.6 16.8 C7.4 16.9 10 16.9 12.6 16.8' />
      <path d='M17.2 14.2 C17.1 16 17.1 17.9 17.2 19.6' />
      <path d='M14.5 16.9 C16.3 16.8 18.1 16.8 19.9 16.9' />
    </StudioSvg>
  )
}

export function ListTodo(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.3 5.9 C4.4 5 5 4.5 6 4.5 L8.6 4.5 C9.5 4.6 10 5.1 10.1 6 L10.1 8.6 C10 9.5 9.5 10 8.6 10.1 L6 10.1 C5 10 4.4 9.5 4.3 8.6 Z'
        className={STUDIO_TINT.teal}
      />
      <path d='M4.5 16.2 L6.3 18 L9.8 14.3' />
      <path d='M13.2 7.2 C15.4 7 17.5 7 19.6 7.2' />
      <path d='M13.2 12.2 C15.4 12.1 17.5 12.1 19.6 12.2' />
      <path d='M13.2 17.2 C15.4 17.3 17.5 17.3 19.6 17.2' />
    </StudioSvg>
  )
}

export function ListTree(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M5 6.4 L19.2 6.4' />
      <path d='M10.4 12.2 L19.2 12.2' />
      <path d='M10.4 17.8 L19.2 17.8' />
      <path d='M5.4 6.6 C5.3 10.4 5.3 13.8 5.4 16.3 C5.5 17.3 6.2 17.8 7.5 17.8 L8.4 17.8' />
      <path d='M5.5 12.2 L8.4 12.2' />
    </StudioSvg>
  )
}

export function Package(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.7 C14.7 4.9 17.1 6.2 19.3 7.6 C19.5 10.6 19.5 13.5 19.3 16.4 C17.1 17.8 14.7 19.1 12 20.3 C9.3 19.1 6.9 17.8 4.7 16.4 C4.5 13.5 4.5 10.6 4.7 7.6 C6.9 6.2 9.3 4.9 12 3.7 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M4.9 7.8 C7.3 9.2 9.6 10.6 12 11.9 C14.4 10.6 16.7 9.2 19.1 7.8' />
      <path d='M12 11.9 C11.9 14.7 11.9 17.4 12 20.1' />
      <path d='M8.4 5.8 C10.8 7.2 13.2 8.5 15.6 9.8' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function SlidersHorizontal(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M4.2 6.8 L9 6.8' />
      <path d='M13.8 6.8 L19.8 6.8' />
      <circle cx='11.4' cy='6.8' r='2.1' className={STUDIO_TINT.teal} />
      <path d='M4.2 12 L14.4 12' />
      <path d='M19 12 L19.8 12' />
      <circle cx='16.7' cy='12' r='2.1' className={STUDIO_TINT.sky} />
      <path d='M4.2 17.2 L5.8 17.2' />
      <path d='M10.4 17.2 L19.8 17.2' />
      <circle cx='8.1' cy='17.2' r='2.1' className={STUDIO_TINT.violet} />
    </StudioSvg>
  )
}

export function SortAsc(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.skySoft} />
      <path d='M11.2 6.8 L19.2 6.8' />
      <path d='M11.2 12 L17.4 12' />
      <path d='M11.2 17.2 L15.2 17.2' />
      <path d='M6.6 5.2 C6.5 9.8 6.5 14.4 6.6 18.8' />
      <path d='M4.3 7.6 C5.1 6.7 5.9 5.9 6.6 5.1 C7.3 5.9 8.1 6.7 8.9 7.6' />
    </StudioSvg>
  )
}

export function SquareIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.8 6.4 C4.9 5 5.8 4.3 7.4 4.3 C10.4 4.2 13.6 4.2 16.6 4.3 C18.2 4.4 19.1 5.1 19.2 6.5 C19.4 9.9 19.4 14.1 19.2 17.5 C19.1 18.9 18.2 19.6 16.6 19.7 C13.6 19.8 10.4 19.8 7.4 19.7 C5.8 19.6 4.9 18.9 4.8 17.5 C4.6 14.1 4.6 9.9 4.8 6.4 Z'
        className={STUDIO_TINT.indigo}
      />
    </StudioSvg>
  )
}

export function Table(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 6.2 C4.3 4.8 5.3 4.1 7 4.1 C10.4 4 13.6 4 17 4.1 C18.7 4.2 19.7 5 19.8 6.4 C20 9.8 20 14.2 19.8 17.6 C19.7 19 18.7 19.8 17 19.9 C13.6 20 10.4 20 7 19.9 C5.3 19.8 4.3 19 4.2 17.6 C4 14.2 4 9.8 4.2 6.2 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M4.3 9.2 C9.5 9 14.5 9 19.7 9.2' />
      <path d='M4.3 14.5 C9.5 14.4 14.5 14.4 19.7 14.5' strokeWidth='1.5' />
      <path d='M9.6 9.2 C9.5 12.8 9.5 16.3 9.6 19.8' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Table2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 6.2 C4.3 4.8 5.3 4.1 7 4.1 C10.4 4 13.6 4 17 4.1 C18.7 4.2 19.7 5 19.8 6.4 C20 9.8 20 14.2 19.8 17.6 C19.7 19 18.7 19.8 17 19.9 C13.6 20 10.4 20 7 19.9 C5.3 19.8 4.3 19 4.2 17.6 C4 14.2 4 9.8 4.2 6.2 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M4.3 9.4 C9.5 9.2 14.5 9.2 19.7 9.4' />
      <path d='M4.3 14.7 C9.5 14.6 14.5 14.6 19.7 14.7' strokeWidth='1.5' />
      <path d='M12 4.2 C11.9 9.4 11.9 14.6 12 19.8' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Ungroup(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.5 6.3 C4.6 5.1 5.4 4.5 6.8 4.5 L12.2 4.5 C13.4 4.6 14 5.3 14.1 6.5 L14.1 10.2 C14 11.4 13.3 12 12 12.1 L6.8 12.1 C5.4 12 4.6 11.3 4.5 10.1 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M9.9 13.8 C10 12.6 10.7 12 12 11.9 L17.2 11.9 C18.6 12 19.4 12.7 19.5 13.9 L19.5 17.7 C19.4 18.9 18.6 19.5 17.2 19.5 L11.8 19.5 C10.6 19.4 10 18.7 9.9 17.5 Z'
        className={STUDIO_TINT.amber}
      />
    </StudioSvg>
  )
}
