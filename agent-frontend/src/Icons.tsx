import React from 'react';

type IconProps = { size?: number; className?: string };

const base = (size: number, className?: string): React.SVGProps<SVGSVGElement> => ({
  width: size,
  height: size,
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.8,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  className,
  'aria-hidden': true,
});

export const ShieldIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>
);
export const UserIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/></svg>
);
export const KeyIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><circle cx="8" cy="15" r="4"/><path d="m10.85 12.15 8.15-8.15"/><path d="m17 5 2 2"/><path d="m15 7 2 2"/></svg>
);
export const EyeIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7z"/><circle cx="12" cy="12" r="3"/></svg>
);
export const EyeOffIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M3 3l18 18"/><path d="M10.6 5.1A9.8 9.8 0 0 1 12 5c6.5 0 10 7 10 7a16 16 0 0 1-3.2 4.1"/><path d="M6.2 6.2A16.5 16.5 0 0 0 2 12s3.5 7 10 7c1.4 0 2.7-.3 3.9-.8"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/></svg>
);
export const PlusIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M12 5v14M5 12h14"/></svg>
);
export const MessageIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>
);
export const LogOutIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/></svg>
);
export const SendIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M22 2 11 13"/><path d="m22 2-7 20-4-9-9-4z"/></svg>
);
export const CopyIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
);
export const CheckIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="m20 6-11 11-5-5"/></svg>
);
export const XIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M18 6 6 18M6 6l12 12"/></svg>
);
export const AlertIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><circle cx="12" cy="12" r="10"/><path d="M12 8v5M12 16h.01"/></svg>
);
export const CheckCircleIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/></svg>
);
export const XCircleIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><circle cx="12" cy="12" r="10"/><path d="m15 9-6 6M9 9l6 6"/></svg>
);
export const ClockIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/></svg>
);
export const BellIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.7 21a2 2 0 0 1-3.4 0"/></svg>
);
export const SlidersIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/></svg>
);
export const MenuIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M3 12h18M3 6h18M3 18h18"/></svg>
);
export const CodeIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/></svg>
);
export const DatabaseIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14c0 1.7 4 3 9 3s9-1.3 9-3V5"/><path d="M3 12c0 1.7 4 3 9 3s9-1.3 9-3"/></svg>
);
export const ExportIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/></svg>
);
export const EditIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.1 2.1 0 0 1 3 3L12 15l-4 1 1-4z"/></svg>
);
export const TrashIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M3 6h18M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/></svg>
);
export const EyeViewIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7z"/><circle cx="12" cy="12" r="3"/></svg>
);
export const LockIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>
);
export const SparkleIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="m12 3 1.9 5.8L20 11l-6.1 2.2L12 19l-1.9-5.8L4 11l6.1-2.2z"/></svg>
);
export const ChevronRightIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="m9 18 6-6-6-6"/></svg>
);
export const ExternalIcon = ({ size = 20, className }: IconProps) => (
  <svg {...base(size, className)}><path d="M15 3h6v6M10 14 21 3"/><path d="M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"/></svg>
);
