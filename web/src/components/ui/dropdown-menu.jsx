import * as DropdownMenuPrimitive from '@radix-ui/react-dropdown-menu';
import { Check } from 'lucide-react';

export const DropdownMenu = DropdownMenuPrimitive.Root;
export const DropdownMenuTrigger = DropdownMenuPrimitive.Trigger;
export const DropdownMenuGroup = DropdownMenuPrimitive.Group;
export const DropdownMenuRadioGroup = DropdownMenuPrimitive.RadioGroup;

export function DropdownMenuContent({ children, ...props }) {
  return (
    <DropdownMenuPrimitive.Portal>
      <DropdownMenuPrimitive.Content data-slot="dropdown-menu-content" className="account-menu" sideOffset={8} {...props}>
        {children}
      </DropdownMenuPrimitive.Content>
    </DropdownMenuPrimitive.Portal>
  );
}

export function DropdownMenuLabel({ children, ...props }) {
  return <DropdownMenuPrimitive.Label className="account-menu-label" {...props}>{children}</DropdownMenuPrimitive.Label>;
}

export function DropdownMenuSeparator() {
  return <DropdownMenuPrimitive.Separator className="account-menu-separator" />;
}

export function DropdownMenuItem({ children, ...props }) {
  return <DropdownMenuPrimitive.Item className="account-menu-item" {...props}>{children}</DropdownMenuPrimitive.Item>;
}

export function DropdownMenuRadioItem({ children, ...props }) {
  return (
    <DropdownMenuPrimitive.RadioItem className="account-menu-item" {...props}>
      {children}
      <DropdownMenuPrimitive.ItemIndicator className="account-menu-indicator"><Check aria-hidden="true" /></DropdownMenuPrimitive.ItemIndicator>
    </DropdownMenuPrimitive.RadioItem>
  );
}
