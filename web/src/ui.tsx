import { useEffect, useRef, useState } from "react";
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
export function Card({ title, children, className, headingClassName }: { title: string; children: ReactNode; className?: string; headingClassName?: string }) {
  return <section className={cn("rounded-[9px] border border-border bg-card p-4",className)}><h2 className={cn("mb-3 text-lg font-semibold",headingClassName)}>{title}</h2>{children}</section>;
}

// 已登记审核共享四类区段；不卸载跨区证据、草稿、确认表单。
export function ArchiveReviewNavigation({prefix}:{prefix:string}) {
  return <nav aria-label="已登记档案审核导航" className="flex flex-wrap gap-2">{([["basic","基本资料"],["members","档案成员"],["edition","发行识别"],["tracks","曲目对应"]] as const).map(([key,label])=><Button key={key} type="button" variant="outline" onClick={()=>{const target=document.getElementById(prefix+"-"+key);target?.scrollIntoView({block:"start"});target?.focus({preventScroll:true});}}>{label}</Button>)}</nav>;
}
// 原生 details 折叠保留子组件状态；外部明确送审时可重新展开。
export function Disclosure({ title, children, initialOpen = false, reveal, lazy = false, focusOnReveal = false }: { title: string; children: ReactNode; initialOpen?: boolean; reveal?: string; lazy?: boolean; focusOnReveal?:boolean }) {
  const [open, setOpen] = useState(initialOpen || !!reveal);
  const [mounted, setMounted] = useState(!lazy || initialOpen || !!reveal);
  const summaryRef=useRef<HTMLElement>(null);
  useEffect(() => { if (reveal) { setOpen(true); setMounted(true); } }, [reveal]);
  useEffect(()=>{
    if(!reveal||!focusOnReveal||!open)return;
    const frame=requestAnimationFrame(()=>{summaryRef.current?.scrollIntoView({block:"start"});summaryRef.current?.focus({preventScroll:true});});
    return ()=>cancelAnimationFrame(frame);
  },[reveal,focusOnReveal,open]);
  return <details className="rounded-xl border border-border bg-card p-3" open={open} onToggle={e => { setOpen(e.currentTarget.open); if (e.currentTarget.open) setMounted(true); }}>
    <summary ref={summaryRef} className="cursor-pointer font-semibold">{title}</summary>
    {mounted && <div className="mt-3 space-y-4">{children}</div>}
  </details>;
}
