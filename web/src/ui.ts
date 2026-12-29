import { signal } from "@preact/signals";

export interface Field {
  name: string;
  label: string;
  type?: "text" | "textarea" | "select" | "checkbox" | "swatch";
  value?: string | boolean;
  options?: { value: string; label: string }[];
  placeholder?: string;
  hint?: string;
  required?: boolean;
}

export interface FormSpec {
  title: string;
  message?: string;
  detail?: string;
  fields?: Field[];
  submit: string;
  danger?: boolean;
}

export type FormValues = Record<string, string | boolean>;

export const dialog = signal<{ spec: FormSpec; resolve: (v: FormValues | null) => void } | null>(null);

export function ask(spec: FormSpec): Promise<FormValues | null> {
  return new Promise((resolve) => {
    dialog.value = {
      spec,
      resolve: (v) => {
        dialog.value = null;
        resolve(v);
      },
    };
  });
}

export async function confirm(spec: { title: string; message: string; detail?: string; submit: string; danger?: boolean }): Promise<boolean> {
  return (await ask({ ...spec, danger: spec.danger ?? true })) !== null;
}

export interface MenuItem {
  label: string;
  onClick?: () => void;
  danger?: boolean;
  disabled?: boolean;
  hint?: string;
  sep?: boolean;
}

export const menu = signal<{ x: number; y: number; items: MenuItem[] } | null>(null);

export function openMenuAt(x: number, y: number, items: MenuItem[]) {
  menu.value = { x, y, items };
}

export function openMenuFor(el: Element, items: MenuItem[]) {
  const r = el.getBoundingClientRect();
  openMenuAt(r.left, r.bottom + 4, items);
}

export function closeMenu() {
  menu.value = null;
}

export const folderPicker = signal<{ resolve: (p: string | null) => void } | null>(null);
export function pickFolderWeb(): Promise<string | null> {
  return new Promise((resolve) => {
    folderPicker.value = {
      resolve: (p) => {
        folderPicker.value = null;
        resolve(p);
      },
    };
  });
}
