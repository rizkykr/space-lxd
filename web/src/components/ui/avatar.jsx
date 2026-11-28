import * as AvatarPrimitive from '@radix-ui/react-avatar';

export function Avatar({ children, ...props }) {
  return <AvatarPrimitive.Root data-slot="avatar" className="account-avatar" {...props}>{children}</AvatarPrimitive.Root>;
}

export function AvatarFallback({ children, ...props }) {
  return <AvatarPrimitive.Fallback data-slot="avatar-fallback" {...props}>{children}</AvatarPrimitive.Fallback>;
}
