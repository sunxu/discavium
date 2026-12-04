import type { ButtonHTMLAttributes, InputHTMLAttributes, ReactNode } from "react";
import { cva } from "class-variance-authority";
import { clsx } from "clsx";
import { twMerge } from "tailwind-merge";

// shadcn/ui 的源码组件模式：仅保留当前需要的本地组件和变体。
const cn = (...values: Parameters<typeof clsx>) => twMerge(clsx(...values));
const variants = cva("inline-flex items-center justify-center rounded-md px-3 py-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 disabled:opacity-50", {
  variants: { variant: { default: "bg-primary text-primary-foreground hover:opacity-90", outline: "border border-border bg-card hover:bg-muted" } },
  defaultVariants: { variant: "default" },
});
export function Button({ variant, className, ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "default" | "outline" }) {
  return <button className={cn(variants({ variant }), className)} {...props} />;
}
export function Input({ className, ...props }: InputHTMLAttributes<HTMLInputElement>) {
  return <input className={cn("w-full rounded-md border border-border bg-card px-3 py-2 text-sm focus-visible:outline-2", className)} {...props} />;
}
export function Card({ title, children }: { title: string; children: ReactNode }) {
  return <section className="rounded-xl border border-border bg-card p-4 shadow-sm"><h2 className="mb-3 text-lg font-semibold">{title}</h2>{children}</section>;
}
