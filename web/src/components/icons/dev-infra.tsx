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

export function ApiGateway(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 4.1 C14.5 5.1 16.9 6.3 19 7.6 L19 16.4 C16.9 17.7 14.5 18.9 12 19.9 C9.5 18.9 7.1 17.7 5 16.4 L5 7.6 C7.1 6.3 9.5 5.1 12 4.1 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M8.6 10.5 L6.7 12 L8.6 13.5' strokeWidth='1.55' />
      <path d='M15.4 10.5 L17.3 12 L15.4 13.5' strokeWidth='1.55' />
      <path d='M10.9 14.4 L13.1 9.6' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Braces(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.violetSoft} />
      <path d='M8.8 5.2 C7.2 5.3 6.5 6.2 6.5 7.8 L6.5 9.8 C6.5 11 5.6 11.7 4.4 12 C5.6 12.3 6.5 13 6.5 14.2 L6.5 16.2 C6.5 17.8 7.2 18.7 8.8 18.8' />
      <path d='M15.2 5.2 C16.8 5.3 17.5 6.2 17.5 7.8 L17.5 9.8 C17.5 11 18.4 11.7 19.6 12 C18.4 12.3 17.5 13 17.5 14.2 L17.5 16.2 C17.5 17.8 16.8 18.7 15.2 18.8' />
    </StudioSvg>
  )
}

export function BrainIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 5.4 C11 4.2 9.1 4.1 8 5.3 C6.3 5.5 5.1 7 5.4 8.7 C4.1 9.8 4 12 5.2 13.3 C4.6 15 5.7 17 7.5 17.3 C8.3 18.9 10.6 19.4 12 18.2 C13.4 19.4 15.7 18.9 16.5 17.3 C18.3 17 19.4 15 18.8 13.3 C20 12 19.9 9.8 18.6 8.7 C18.9 7 17.7 5.5 16 5.3 C14.9 4.1 13 4.2 12 5.4 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M12 5.4 C11.9 9.7 11.9 14 12 18.2' strokeWidth='1.5' />
      <path d='M8.4 9.2 C9.4 9.8 9.8 10.9 9.2 12' strokeWidth='1.45' />
      <path d='M15.6 9.2 C14.6 9.8 14.2 10.9 14.8 12' strokeWidth='1.45' />
    </StudioSvg>
  )
}

export function Cloud(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M7.4 18.4 C5 18.4 3.5 16.7 3.7 14.5 C3.8 12.6 5.2 11.3 7 11.1 C7.5 7.9 10.1 5.7 13.3 5.9 C16.3 6.1 18.4 8.4 18.6 11.3 C20.1 11.8 20.8 13.4 20.5 15.1 C20.2 17 18.7 18.3 16.7 18.4 Z'
        className={STUDIO_TINT.sky}
      />
    </StudioSvg>
  )
}

export function Code(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M8.6 7.4 C6.9 9 5.5 10.5 4.2 12 C5.5 13.5 6.9 15 8.6 16.6' />
      <path d='M15.4 7.4 C17.1 9 18.5 10.5 19.8 12 C18.5 13.5 17.1 15 15.4 16.6' />
    </StudioSvg>
  )
}

export function Code2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M7.8 8.2 C6.3 9.5 5.1 10.8 4 12 C5.1 13.2 6.3 14.5 7.8 15.8' />
      <path d='M16.2 8.2 C17.7 9.5 18.9 10.8 20 12 C18.9 13.2 17.7 14.5 16.2 15.8' />
      <path d='M13.8 6.4 C12.6 10.1 11.4 13.9 10.2 17.6' />
    </StudioSvg>
  )
}

export function CodeSquareIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.2 C4.5 4.9 5.5 4.2 7.2 4.2 C10.6 4 13.8 4 16.8 4.2 C18.6 4.3 19.6 5.1 19.7 6.5 C19.9 9.7 19.9 13.3 19.6 16.7 C19.5 18.3 18.4 19.3 16.6 19.4 C13.4 19.6 10.4 19.6 7.3 19.4 C5.4 19.3 4.4 18.3 4.3 16.6 C4.1 13.4 4.1 9.6 4.4 6.2 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M9.8 9.2 L7.2 12 L9.8 14.8' strokeWidth='1.65' />
      <path d='M14.2 9.2 L16.8 12 L14.2 14.8' strokeWidth='1.65' />
    </StudioSvg>
  )
}

export function CpuIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M6.6 7.8 C6.7 6.7 7.4 6.1 8.8 6.1 L15.2 6.1 C16.6 6.1 17.3 6.7 17.4 7.8 C17.6 10.6 17.6 13.4 17.4 16.2 C17.3 17.3 16.6 17.9 15.2 17.9 L8.8 17.9 C7.4 17.9 6.7 17.3 6.6 16.2 C6.4 13.4 6.4 10.6 6.6 7.8 Z'
        className={STUDIO_TINT.teal}
      />
      <path
        d='M9.8 9.8 L14.2 9.8 L14.2 14.2 L9.8 14.2 Z'
        className={STUDIO_TINT.sky}
        strokeWidth='1.5'
      />
      <path d='M9.4 3.5 L9.4 5.9' strokeWidth='1.55' />
      <path d='M14.6 3.5 L14.6 5.9' strokeWidth='1.55' />
      <path d='M9.4 18.1 L9.4 20.5' strokeWidth='1.55' />
      <path d='M14.6 18.1 L14.6 20.5' strokeWidth='1.55' />
      <path d='M3.5 9.4 L5.9 9.4' strokeWidth='1.55' />
      <path d='M3.5 14.6 L5.9 14.6' strokeWidth='1.55' />
      <path d='M18.1 9.4 L20.5 9.4' strokeWidth='1.55' />
      <path d='M18.1 14.6 L20.5 14.6' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Database(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.2 6.7 C5.2 5 8.2 3.8 12 3.8 C15.8 3.8 18.8 5 18.8 6.7 L18.8 17.3 C18.8 19 15.8 20.2 12 20.2 C8.2 20.2 5.2 19 5.2 17.3 Z'
        className={STUDIO_TINT.teal}
      />
      <path d='M5.3 6.8 C6.8 8.3 9.2 9 12 9 C14.8 9 17.2 8.3 18.7 6.8' />
      <path
        d='M5.3 12.1 C6.8 13.6 9.2 14.3 12 14.3 C14.8 14.3 17.2 13.6 18.7 12.1'
        strokeWidth='1.55'
      />
    </StudioSvg>
  )
}

export function FlaskConical(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M9.4 4.2 L14.6 4.2 L14.4 9.5 L18.9 16.8 C19.6 18 18.8 19.6 17.2 19.7 L6.8 19.7 C5.2 19.6 4.4 18 5.1 16.8 L9.6 9.5 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M8.1 4.2 C10.6 4 13.4 4 15.9 4.2' />
      <path d='M7.2 14.4 C10.3 13.8 13.7 14.9 16.8 14.3' strokeWidth='1.5' />
      <circle cx='10.8' cy='17' r='0.85' fill='currentColor' stroke='none' />
      <circle cx='13.6' cy='16.3' r='0.65' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function GitBranch(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='6.8' cy='6.4' r='2.5' className={STUDIO_TINT.violet} />
      <circle cx='6.8' cy='17.6' r='2.5' className={STUDIO_TINT.sky} />
      <circle cx='17.2' cy='7.4' r='2.5' className={STUDIO_TINT.emerald} />
      <path d='M6.8 9.1 C6.7 11.1 6.7 13.1 6.8 15' />
      <path d='M17.2 10.1 C17.1 13.5 14.5 15.6 9.4 17' />
    </StudioSvg>
  )
}

export function Globe(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M12 3.8 C16.7 3.7 20.3 7.3 20.2 12 C20.3 16.7 16.7 20.3 12 20.2 C7.3 20.3 3.7 16.7 3.8 12 C3.7 7.3 7.3 3.7 12 3.8 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M4.1 12 C9.3 11.8 14.7 11.8 19.9 12' strokeWidth='1.55' />
      <path
        d='M12 3.9 C14.6 6.4 15.6 9.1 15.6 12 C15.6 14.9 14.6 17.6 12 20.1'
        strokeWidth='1.55'
      />
      <path
        d='M12 3.9 C9.4 6.4 8.4 9.1 8.4 12 C8.4 14.9 9.4 17.6 12 20.1'
        strokeWidth='1.55'
      />
    </StudioSvg>
  )
}

export function HardDrive(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 13.4 L6.4 6.4 C6.8 5.2 7.6 4.7 9 4.7 L15 4.7 C16.4 4.7 17.2 5.2 17.6 6.4 L19.8 13.4 L19.8 17.2 C19.7 18.6 18.8 19.3 17.3 19.4 L6.7 19.4 C5.2 19.3 4.3 18.6 4.2 17.2 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M4.3 13.4 C9.4 13.2 14.6 13.2 19.7 13.4' />
      <circle cx='7.6' cy='16.4' r='0.95' fill='currentColor' stroke='none' />
      <circle cx='11' cy='16.4' r='0.95' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function Hash(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.indigoSoft} />
      <path d='M4.6 9.3 C9.5 9.1 14.5 9.1 19.4 9.3' />
      <path d='M4.6 14.8 C9.5 14.7 14.5 14.7 19.4 14.8' />
      <path d='M10.2 4.4 C9.5 9.5 8.8 14.5 8.1 19.6' />
      <path d='M15.9 4.4 C15.2 9.5 14.5 14.5 13.8 19.6' />
    </StudioSvg>
  )
}

export function Link(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.skySoft} />
      <path d='M10.2 13.8 C8.8 12.4 8.9 10.1 10.4 8.6 L13.4 5.6 C14.9 4.1 17.2 4.1 18.6 5.5 C20 6.9 20 9.2 18.5 10.7 L16.7 12.5' />
      <path d='M13.8 10.2 C15.2 11.6 15.1 13.9 13.6 15.4 L10.6 18.4 C9.1 19.9 6.8 19.9 5.4 18.5 C4 17.1 4 14.8 5.5 13.3 L7.3 11.5' />
    </StudioSvg>
  )
}

export function Link2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.tealSoft} />
      <path d='M9.4 8.2 L7.4 8.2 C5.1 8.2 3.6 9.8 3.6 12 C3.6 14.2 5.1 15.8 7.4 15.8 L9.4 15.8' />
      <path d='M14.6 8.2 L16.6 8.2 C18.9 8.2 20.4 9.8 20.4 12 C20.4 14.2 18.9 15.8 16.6 15.8 L14.6 15.8' />
      <path d='M8.6 12 C10.9 11.9 13.1 11.9 15.4 12' />
    </StudioSvg>
  )
}

export function Link2Off(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.roseSoft} />
      <path d='M9.4 15.8 L7.4 15.8 C5.1 15.8 3.6 14.2 3.6 12 C3.6 10.4 4.5 9.1 5.9 8.5' />
      <path d='M14.6 8.2 L16.6 8.2 C18.9 8.2 20.4 9.8 20.4 12 C20.4 13.6 19.5 14.9 18.1 15.5' />
      <path d='M4.1 4.1 C9.4 9.4 14.6 14.6 19.9 19.9' />
    </StudioSvg>
  )
}

export function Network(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M9.5 4.6 C9.6 4 10.1 3.7 10.9 3.7 L13.1 3.7 C13.9 3.7 14.4 4 14.5 4.6 L14.5 7.7 C14.4 8.3 13.9 8.6 13.1 8.6 L10.9 8.6 C10.1 8.6 9.6 8.3 9.5 7.7 Z'
        className={STUDIO_TINT.indigo}
      />
      <path
        d='M4.1 16.3 C4.2 15.7 4.7 15.4 5.5 15.4 L7.7 15.4 C8.5 15.4 9 15.7 9.1 16.3 L9.1 19.4 C9 20 8.5 20.3 7.7 20.3 L5.5 20.3 C4.7 20.3 4.2 20 4.1 19.4 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M14.9 16.3 C15 15.7 15.5 15.4 16.3 15.4 L18.5 15.4 C19.3 15.4 19.8 15.7 19.9 16.3 L19.9 19.4 C19.8 20 19.3 20.3 18.5 20.3 L16.3 20.3 C15.5 20.3 15 20 14.9 19.4 Z'
        className={STUDIO_TINT.teal}
      />
      <path d='M12 8.8 L12 12.2' />
      <path d='M6.6 15.2 L6.6 12.3 L17.4 12.3 L17.4 15.2' />
    </StudioSvg>
  )
}

export function PlugZap(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M8.4 11.4 L15.6 11.4 L15.4 14.2 C15.2 16 13.8 17.2 12 17.2 C10.2 17.2 8.8 16 8.6 14.2 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M12 17.3 L12 20.4' />
      <path d='M6.8 11.4 L17.2 11.4' />
      <path d='M12.6 3.5 L10.2 7.2 L13.8 7.2 L11.4 10.6' strokeWidth='1.6' />
    </StudioSvg>
  )
}

export function Puzzle(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.4 7.4 C5.5 6.4 6.2 5.9 7.4 5.9 L9.8 5.9 C9.8 4.4 10.8 3.6 12 3.6 C13.2 3.6 14.2 4.4 14.2 5.9 L16.6 5.9 C17.8 5.9 18.5 6.4 18.6 7.4 L18.6 9.8 C20.1 9.8 20.9 10.8 20.9 12 C20.9 13.2 20.1 14.2 18.6 14.2 L18.6 16.6 C18.5 17.8 17.8 18.5 16.6 18.6 L7.4 18.6 C6.2 18.5 5.5 17.8 5.4 16.6 L5.4 14.2 C6.8 14.2 7.6 13.2 7.6 12 C7.6 10.8 6.8 9.8 5.4 9.8 Z'
        className={STUDIO_TINT.violet}
      />
    </StudioSvg>
  )
}

export function Radio(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='12' r='2.3' className={STUDIO_TINT.teal} />
      <path d='M8.3 8.4 C6.3 10.4 6.3 13.6 8.3 15.6' />
      <path d='M15.7 8.4 C17.7 10.4 17.7 13.6 15.7 15.6' />
      <path d='M5.5 5.6 C2.3 9.1 2.3 14.9 5.5 18.4' strokeWidth='1.55' />
      <path d='M18.5 5.6 C21.7 9.1 21.7 14.9 18.5 18.4' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function RadioTower(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d='M12 10.2 L16.6 20 L7.4 20 Z' className={STUDIO_TINT.sky} />
      <circle cx='12' cy='9.2' r='1.7' className={STUDIO_TINT.amber} />
      <path d='M8.8 6.4 C7.3 8 7.3 10.5 8.8 12.1' strokeWidth='1.55' />
      <path d='M15.2 6.4 C16.7 8 16.7 10.5 15.2 12.1' strokeWidth='1.55' />
      <path d='M6.2 4 C3.6 6.9 3.6 11.6 6.2 14.5' strokeWidth='1.45' />
      <path d='M17.8 4 C20.4 6.9 20.4 11.6 17.8 14.5' strokeWidth='1.45' />
      <path d='M9.4 16 L14.6 16' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Route(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='6.2' cy='18.2' r='2.4' className={STUDIO_TINT.teal} />
      <circle cx='17.8' cy='5.8' r='2.4' className={STUDIO_TINT.emerald} />
      <path d='M8.8 18.2 L14.8 18.2 C16.9 18.2 18.2 16.9 18.2 15 C18.2 13.1 16.8 12 14.8 12 L9.2 12 C7.2 12 5.8 10.8 5.8 9 C5.8 7.1 7.1 5.8 9.2 5.8 L15.2 5.8' />
    </StudioSvg>
  )
}

export function Server(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 5.7 C4.3 4.7 5.1 4.1 6.5 4.1 L17.5 4.1 C18.9 4.1 19.7 4.7 19.8 5.7 L19.8 9.4 C19.7 10.4 18.9 11 17.5 11 L6.5 11 C5.1 11 4.3 10.4 4.2 9.4 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M4.2 14.6 C4.3 13.6 5.1 13 6.5 13 L17.5 13 C18.9 13 19.7 13.6 19.8 14.6 L19.8 18.3 C19.7 19.3 18.9 19.9 17.5 19.9 L6.5 19.9 C5.1 19.9 4.3 19.3 4.2 18.3 Z'
        className={STUDIO_TINT.indigo}
      />
      <circle cx='7.5' cy='7.5' r='0.9' fill='currentColor' stroke='none' />
      <circle cx='7.5' cy='16.5' r='0.9' fill='currentColor' stroke='none' />
      <path d='M13.6 7.5 L16.6 7.5' strokeWidth='1.55' />
      <path d='M13.6 16.5 L16.6 16.5' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function ServerCog(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 5.6 C4.3 4.7 5.1 4.1 6.5 4.1 L17.5 4.1 C18.9 4.1 19.7 4.7 19.8 5.6 L19.8 9.1 C19.7 10 18.9 10.6 17.5 10.6 L6.5 10.6 C5.1 10.6 4.3 10 4.2 9.1 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M10.4 19.8 L6.5 19.8 C5.1 19.8 4.3 19.2 4.2 18.2 L4.2 14.6 C4.3 13.6 5.1 13 6.5 13 L10.2 13' />
      <circle cx='7.5' cy='7.4' r='0.85' fill='currentColor' stroke='none' />
      <circle cx='7.5' cy='16.4' r='0.85' fill='currentColor' stroke='none' />
      <circle cx='16.3' cy='16.3' r='2.5' className={STUDIO_TINT.teal} />
      <path d='M16.3 12.6 L16.3 13.6' strokeWidth='1.5' />
      <path d='M16.3 19 L16.3 20' strokeWidth='1.5' />
      <path d='M12.6 16.3 L13.6 16.3' strokeWidth='1.5' />
      <path d='M19 16.3 L20 16.3' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Terminal(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.emeraldSoft} />
      <path d='M5 7.4 C6.9 9.1 8.5 10.5 10.1 11.9 C8.5 13.4 6.9 14.8 5 16.6' />
      <path d='M12.2 16.6 C14.6 16.4 17 16.4 19.4 16.6' />
    </StudioSvg>
  )
}

export function TerminalSquare(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.4 6.2 C4.5 4.9 5.5 4.2 7.2 4.2 C10.6 4 13.8 4 16.8 4.2 C18.6 4.3 19.6 5.1 19.7 6.5 C19.9 9.7 19.9 13.3 19.6 16.7 C19.5 18.3 18.4 19.3 16.6 19.4 C13.4 19.6 10.4 19.6 7.3 19.4 C5.4 19.3 4.4 18.3 4.3 16.6 C4.1 13.4 4.1 9.6 4.4 6.2 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M7.8 10.1 C8.8 10.9 9.5 11.4 10.2 11.9 C9.4 12.6 8.7 13.2 7.8 14' />
      <path d='M12.2 14.1 C13.5 14 14.8 14 16 14.1' />
      <circle cx='8' cy='7.1' r='0.6' fill='currentColor' stroke='none' />
      <circle cx='10.4' cy='7.1' r='0.6' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function TestTube(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M14.2 4.5 L19.5 9.8 L10.3 19 C8.8 20.5 6.4 20.5 5 19 C3.5 17.6 3.5 15.2 5 13.7 Z'
        className={STUDIO_TINT.teal}
      />
      <path d='M13.1 3.4 L20.6 10.9' />
      <path d='M8.2 11.6 C10.1 12.1 11.7 12.6 13.4 13.2' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Unlink(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path d={PUDDLE_ROUND} className={STUDIO_TINT.roseSoft} />
      <path d='M16.9 11.9 L18.5 10.3 C19.9 8.9 19.9 6.6 18.5 5.2 C17.1 3.8 14.8 3.8 13.4 5.2 L11.8 6.8' />
      <path d='M7.1 12.1 L5.5 13.7 C4.1 15.1 4.1 17.4 5.5 18.8 C6.9 20.2 9.2 20.2 10.6 18.8 L12.2 17.2' />
      <path d='M8 4.2 L8 6.8' strokeWidth='1.5' />
      <path d='M4.2 8 L6.8 8' strokeWidth='1.5' />
      <path d='M16 17.2 L16 19.8' strokeWidth='1.5' />
      <path d='M17.2 16 L19.8 16' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function Webhook(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <circle cx='12' cy='6.6' r='2.6' className={STUDIO_TINT.violet} />
      <circle cx='6.8' cy='16.8' r='2.6' className={STUDIO_TINT.sky} />
      <circle cx='17.2' cy='16.8' r='2.6' className={STUDIO_TINT.teal} />
      <path d='M10.4 8.9 C9 11.3 8 13.1 7.2 14.3' />
      <path d='M9.5 16.8 C11.4 16.9 13 16.9 14.5 16.8' />
      <path d='M16.4 14.3 C15.5 12.5 14.5 10.7 13.6 8.9' />
    </StudioSvg>
  )
}
