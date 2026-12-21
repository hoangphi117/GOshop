import React from "react";

export default function ProductsCatalogLoading() {
  return (
    <div className="bg-[#F5F5F5] min-h-screen py-5 animate-pulse">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 space-y-5">
        {/* Header Card Skeleton */}
        <div className="bg-white border border-slate-200/90 rounded-xs p-5 space-y-2.5">
          <div className="h-7 w-64 rounded bg-slate-200" />
          <div className="h-4 w-96 max-w-full rounded bg-slate-200" />
        </div>

        {/* 2-Column Catalog Layout */}
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
          {/* Sidebar Skeleton */}
          <aside className="lg:col-span-3">
            <div className="bg-white border border-slate-200/90 rounded-[8px] p-4 space-y-4">
              <div className="h-5 w-24 rounded bg-slate-200" />
              <div className="space-y-2">
                {Array.from({ length: 6 }).map((_, i) => (
                  <div key={i} className="h-8 w-full rounded bg-slate-200" />
                ))}
              </div>
              <div className="h-5 w-28 rounded bg-slate-200 pt-2" />
              <div className="space-y-2">
                {Array.from({ length: 4 }).map((_, i) => (
                  <div key={i} className="h-7 w-full rounded bg-slate-200" />
                ))}
              </div>
            </div>
          </aside>

          {/* Product Grid Skeleton */}
          <main className="lg:col-span-9 space-y-4">
            <div className="bg-white border border-slate-200/90 rounded-xs p-3.5 h-14" />
            <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-5 gap-3">
              {Array.from({ length: 10 }).map((_, i) => (
                <div
                  key={i}
                  className="rounded-lg border border-[#ECECEC] p-3 space-y-3 bg-white"
                >
                  <div className="aspect-[4/3] rounded-[6px] bg-slate-200" />
                  <div className="h-4 w-full rounded bg-slate-200" />
                  <div className="h-4 w-2/3 rounded bg-slate-200" />
                  <div className="h-5 w-1/2 rounded bg-slate-200" />
                </div>
              ))}
            </div>
          </main>
        </div>
      </div>
    </div>
  );
}
