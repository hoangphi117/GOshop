"use client";

import React, { useState } from "react";
import Link from "next/link";
import { Loader2, ArrowRight } from "lucide-react";
import type { Category, Product } from "@/lib/api-server";
import { API_BASE_URL, API_KEY } from "@/lib/api";
import { RecommendationSection } from "@/components/home/recommendation-section";

interface LoadMoreCategoriesProps {
  remainingCategories: Category[];
  startIndex: number;
  categoryPerks: string[];
  firstCategorySlug?: string;
}

interface CategoryShelf {
  category: Category;
  products: Product[];
}

export function LoadMoreCategories({
  remainingCategories,
  startIndex,
  categoryPerks,
  firstCategorySlug,
}: LoadMoreCategoriesProps) {
  const [shelves, setShelves] = useState<CategoryShelf[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [hasLoadedAll, setHasLoadedAll] = useState(
    remainingCategories.length === 0,
  );

  const handleLoadMore = async () => {
    if (isLoading || hasLoadedAll) return;
    setIsLoading(true);
    try {
      const results = await Promise.all(
        remainingCategories.map(async (cat) => {
          const res = await fetch(
            `${API_BASE_URL}/api/v1/products?category=${encodeURIComponent(cat.slug)}&limit=10`,
            {
              headers: API_KEY ? { "x-api-key": API_KEY } : undefined,
            },
          );
          if (!res.ok) return { category: cat, products: [] as Product[] };
          const json = await res.json().catch(() => null);
          const list: Product[] = Array.isArray(json?.data)
            ? json.data
            : json?.data?.data || json?.data?.products || [];
          return { category: cat, products: list };
        }),
      );
      setShelves(results.filter((s) => s.products.length > 0));
      setHasLoadedAll(true);
    } finally {
      setIsLoading(false);
    }
  };

  return (
    <>
      {shelves.map(({ category, products }, idx) => {
        const categoryTitle =
          category.category_name || category.name || category.slug;
        const subcategories = (category.children || []).map((sub) => ({
          name: sub.category_name || sub.name || sub.slug,
          href: `/products?category=${sub.slug}`,
        }));
        return (
          <RecommendationSection
            key={category.uuid || category.slug}
            initialShelf={{ source: "category", items: products }}
            limit={10}
            title={categoryTitle}
            subtitle=""
            highlightPerk={
              categoryPerks[(startIndex + idx) % categoryPerks.length]
            }
            subcategories={subcategories}
            seeAllHref={`/products?category=${category.slug}`}
            isStatic={true}
          />
        );
      })}

      <div className="w-full max-w-7xl mx-auto px-4 sm:px-6 pt-2 pb-4 flex justify-center">
        {!hasLoadedAll ? (
          <button
            type="button"
            onClick={handleLoadMore}
            disabled={isLoading}
            className="inline-flex items-center justify-center gap-2 w-md px-8 py-2.5 rounded-sm border border-[#007D9C] bg-white  text-[#007D9C] text-sm font-medium uppercase tracking-wide font-heading transition-colors cursor-pointer disabled:opacity-60"
          >
            {isLoading && <Loader2 className="w-4 h-4 animate-spin" />}
            <span>{isLoading ? "Loading..." : "LOAD MORE"}</span>
          </button>
        ) : (
          <Link
            href={
              firstCategorySlug
                ? `/products?category=${encodeURIComponent(firstCategorySlug)}`
                : "/products"
            }
            className="inline-flex items-center justify-center gap-2 w-md px-8 py-2.5 rounded-sm border  border-[#007D9C] bg-white  text-[#007D9C]  text-sm font-medium uppercase tracking-wide font-heading transition-colors"
          >
            <span>Browse All Products</span>
            <ArrowRight className="w-4 h-4" />
          </Link>
        )}
      </div>
    </>
  );
}
