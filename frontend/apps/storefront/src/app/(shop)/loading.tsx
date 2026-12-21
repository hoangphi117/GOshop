import React from "react";

export default function HomeLoading() {
  return (
    <div className="flex flex-col min-h-screen bg-[#F5F5F5] pb-6 animate-pulse">
      {/* Hero Bento Skeleton */}
      <section className="w-full bg-white border-b border-[#ECECEC] py-3 sm:py-4 mb-4">
        <div className="w-full max-w-7xl mx-auto px-4 sm:px-6">
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-3">
            <div className="lg:col-span-8 rounded-[10px] bg-slate-200 aspect-[16/9] sm:aspect-[21/9] lg:aspect-auto lg:h-[340px] xl:h-[370px]" />
            <div className="lg:col-span-4 grid grid-cols-2 lg:grid-cols-1 lg:grid-rows-2 gap-3 lg:h-[340px] xl:h-[370px]">
              <div className="rounded-[10px] bg-slate-200 h-24 sm:h-28 lg:h-full" />
              <div className="rounded-[10px] bg-slate-200 h-24 sm:h-28 lg:h-full" />
            </div>
          </div>
        </div>
      </section>

      {/* Category Strip Skeleton */}
      <div className="w-full max-w-7xl mx-auto px-4 sm:px-6 mb-4">
        <div className="bg-white rounded-[10px] border border-[#ECECEC] p-4 grid grid-cols-4 sm:grid-cols-8 gap-3">
          {Array.from({ length: 8 }).map((_, i) => (
            <div key={i} className="flex flex-col items-center gap-2">
              <div className="w-12 h-12 rounded-lg bg-slate-200" />
              <div className="h-3 w-14 rounded bg-slate-200" />
            </div>
          ))}
        </div>
      </div>

      {/* Product Shelf Skeleton */}
      <div className="w-full max-w-7xl mx-auto px-4 sm:px-6">
        <div className="bg-white rounded-[10px] border border-[#ECECEC] p-4 sm:p-5 space-y-4">
          <div className="flex items-center justify-between">
            <div className="h-6 w-44 rounded bg-slate-200" />
            <div className="h-4 w-16 rounded bg-slate-200" />
          </div>
          <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-5 gap-3">
            {Array.from({ length: 5 }).map((_, i) => (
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
        </div>
      </div>
    </div>
  );
}
