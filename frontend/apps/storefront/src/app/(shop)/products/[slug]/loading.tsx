import React from "react";

export default function ProductDetailLoading() {
  return (
    <div className="bg-[#F5F5F5] min-h-screen py-4 sm:py-6 animate-pulse">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 space-y-4">
        {/* Breadcrumb Skeleton */}
        <div className="h-4 w-64 rounded bg-slate-200" />

        {/* Main PDP Card Skeleton */}
        <section className="bg-white rounded-[10px] border border-[#ECECEC] p-4 sm:p-6">
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 lg:gap-8">
            {/* Left Media Gallery */}
            <div className="lg:col-span-5 space-y-3">
              <div className="aspect-square w-full rounded-lg bg-slate-200" />
              <div className="flex gap-2">
                {Array.from({ length: 4 }).map((_, i) => (
                  <div key={i} className="w-16 h-16 rounded-md bg-slate-200" />
                ))}
              </div>
            </div>

            {/* Right Info & CTAs */}
            <div className="lg:col-span-7 space-y-4">
              <div className="h-7 w-4/5 rounded bg-slate-200" />
              <div className="h-4 w-48 rounded bg-slate-200" />
              <div className="h-10 w-44 rounded bg-slate-200" />
              <div className="space-y-2 py-3 border-y border-[#F0F0F0]">
                <div className="h-4 w-72 rounded bg-slate-200" />
                <div className="h-4 w-64 rounded bg-slate-200" />
              </div>
              <div className="flex gap-2">
                {Array.from({ length: 3 }).map((_, i) => (
                  <div key={i} className="h-10 w-24 rounded-md bg-slate-200" />
                ))}
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2">
                <div className="h-12 rounded-[6px] bg-slate-200" />
                <div className="h-12 rounded-[6px] bg-slate-200" />
              </div>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}
