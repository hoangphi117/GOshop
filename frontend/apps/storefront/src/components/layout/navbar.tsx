"use client";

import React, { useState, useEffect, useRef } from "react";
import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCartStore } from "@/stores/cart-store";
import { useAuthStore } from "@/stores/auth-store";
import {
  ShoppingCart,
  User,
  Menu,
  X,
  Flame,
  Phone,
  HelpCircle,
  Clipboard,
  Package,
  LogOut,
  ChevronDown,
  RotateCcw,
  Ghost,
  Shirt,
  Gamepad2,
  Cable,
  Headphones,
  Camera,
  MonitorSmartphone,
  House,
} from "lucide-react";
import { useMounted } from "@/hooks/use-mounted";
import { NotificationPopover } from "@/components/layout/notification-popover";
import { SearchAutocomplete } from "@/components/layout/search-autocomplete";
import { Button } from "@/components/ui/button";
import { authFetch } from "@/lib/api";
import { blockDeviceIntent } from "@/lib/device-intent";
import { useQueryClient } from "@tanstack/react-query";
import { resetChatSession } from "@/hooks/use-chat";
import { getImageUrl } from "@/lib/utils";

export function Navbar({ recentSearches = [] }: { recentSearches?: string[] }) {
  const router = useRouter();
  const { getTotalItems, openDrawer } = useCartStore();
  const { user, accessToken, reset, setUser } = useAuthStore();
  const queryClient = useQueryClient();

  const mounted = useMounted();
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [userDropdownOpen, setUserDropdownOpen] = useState(false);
  const [isScrolled, setIsScrolled] = useState(false);
  const userMenuRef = useRef<HTMLDivElement>(null);

  const isAuthenticated = Boolean(user && accessToken);
  const totalCartItems = mounted && isAuthenticated ? getTotalItems() : 0;

  // Detect window scroll to toggle compact sticky header style
  useEffect(() => {
    const handleScroll = () => {
      setIsScrolled(window.scrollY > 30);
    };

    handleScroll();
    window.addEventListener("scroll", handleScroll, { passive: true });
    return () => window.removeEventListener("scroll", handleScroll);
  }, []);

  // Close dropdown on outside click
  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (
        userMenuRef.current &&
        !userMenuRef.current.contains(e.target as Node)
      ) {
        setUserDropdownOpen(false);
      }
    };
    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  // The persisted store can predate the avatar field (or an account may set one
  // on another tab, e.g. the Google picture at signup), so the display profile
  // is re-synced once per session instead of trusting stale localStorage.
  useEffect(() => {
    if (!accessToken) return;

    let cancelled = false;
    authFetch("/api/v1/users/me")
      .then((res) => (res.ok ? res.json() : null))
      .then((json) => {
        const profile = json?.data;
        if (cancelled || !profile) return;
        const current = useAuthStore.getState().user;
        if (!current) return;
        const avatarUrl = profile.avatar_url || "";
        const fullName = profile.full_name || current.fullName;
        if (
          avatarUrl !== (current.avatarUrl || "") ||
          fullName !== current.fullName
        ) {
          setUser({ ...current, avatarUrl, fullName });
        }
      })
      .catch(() => {});

    return () => {
      cancelled = true;
    };
  }, [accessToken, setUser]);

  const handleCartClick = () => {
    if (!isAuthenticated) {
      router.push("/login?redirect=/cart");
      return;
    }
    openDrawer();
  };

  const handleLogout = async () => {
    try {
      // Refresh token is an HttpOnly cookie; logout reads it server-side.
      await authFetch("/api/v1/auth/logout", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({}),
      });
    } catch {
      // Ignore network errors on logout
    }
    // Keep the anon cookie — the history behind it is the visitor's and comes
    // back on the next sign-in — but stop ranking shelves from it.
    blockDeviceIntent();
    // The chat cache and the assistant transcript are account data held in the
    // browser; without this the next login on this device opens the previous
    // customer's messages in both tabs.
    resetChatSession(queryClient);
    reset();
    setUserDropdownOpen(false);
    router.push("/login");
  };

  interface NavCategoryItem {
    name: string;
    href: string;
    badge?: string;
    children?: { name: string; href: string }[];
  }

  const [apiCategories, setApiCategories] = useState<NavCategoryItem[]>([]);

  useEffect(() => {
    fetch(
      `${process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080"}/api/v1/categories/tree`,
    )
      .then((res) => (res.ok ? res.json() : null))
      .then((json) => {
        if (json?.data && Array.isArray(json.data)) {
          const cats = json.data.slice(0, 6).map(
            (
              c: {
                category_name?: string;
                name?: string;
                slug?: string;
                uuid?: string;
                children?: Array<{
                  category_name?: string;
                  name?: string;
                  slug?: string;
                  uuid?: string;
                }>;
              },
              idx: number,
            ) => ({
              name: c.category_name || c.name || `Category ${idx}`,
              href: `/products?category=${c.slug || c.uuid || idx}`,
              children: c.children?.map((sub) => ({
                name: sub.category_name || sub.name || "Subcategory",
                href: `/products?category=${sub.slug || sub.uuid}`,
              })),
            }),
          );
          setApiCategories(cats);
        }
      })
      .catch(() => {});
  }, []);

  const defaultNavCategories: {
    name: string;
    href: string;
    icon: React.ElementType;
    badge?: string;
    isHighlight?: boolean;
    children?: { name: string; href: string }[];
  }[] = [
    {
      name: "Smartphones",
      href: "/products?category=smartphones-tablets",
      icon: Ghost,
      badge: "Popular",
      isHighlight: false,
    },
    {
      name: "Laptops",
      href: "/products?category=laptops-computers",
      icon: Shirt,
      isHighlight: false,
    },
    {
      name: "Audio & Sound",
      href: "/products?category=audio-sound",
      icon: Package,
      isHighlight: false,
    },
    {
      name: "Gaming Gear",
      href: "/products?category=gaming-consoles",
      icon: Gamepad2,
      isHighlight: false,
    },
  ];

  const dynamicCategories: {
    name: string;
    href: string;
    icon: React.ElementType;
    badge?: string;
    isHighlight?: boolean;
    children?: { name: string; href: string }[];
  }[] =
    apiCategories.length > 0
      ? apiCategories.map((cat, idx) => ({
          ...cat,
          icon:
            idx === 0
              ? Cable
              : idx === 1
                ? Headphones
                : idx === 2
                  ? Camera
                  : idx === 3
                    ? Gamepad2
                    : idx === 4
                      ? MonitorSmartphone
                      : House,
          isHighlight: false,
        }))
      : defaultNavCategories;

  const navCategories: {
    name: string;
    href: string;
    icon: React.ElementType;
    badge?: string;
    isHighlight?: boolean;
    children?: { name: string; href: string }[];
  }[] = [...dynamicCategories];

  return (
    <header className="sticky top-0 left-0 right-0 z-40 w-full transition-all duration-200">
      {/* 1. Top Utility & Announcement Bar */}
      <div className="bg-[#071F2C] text-[#B0CDD9] text-xs border-b border-[#00384D] py-1.5 px-4 sm:px-6">
        <div className="max-w-7xl mx-auto flex items-center justify-between gap-4 font-body">
          {/* Left: Dynamic Announcement Ticker */}
          <div className="flex items-center gap-2 overflow-hidden truncate">
            <span className="inline-flex items-center gap-1 bg-[#F26522] text-white px-2.5 py-0.5 rounded-full text-[10px] font-extrabold uppercase tracking-wider shrink-0 shadow-xs">
              <Flame className="w-3 h-3 fill-white" />
              <span>GOPHER DROP 04</span>
            </span>
            <p className="truncate text-[#E0F7FC] text-xs">
              Free Nationwide Express Delivery on all orders over 500,000₫ •
              100% Authentic Merch Guarantee
            </p>
          </div>

          {/* Right: Quick Utility Links */}
          <div className="hidden lg:flex items-center gap-4 text-[#B0CDD9] shrink-0 text-xs font-medium">
            <Link
              href="/account/orders"
              className="hover:text-[#E0F7FC] transition-colors flex items-center gap-1.5"
            >
              <Package className="w-3.5 h-3.5" />
              <span>Track Order</span>
            </Link>
            <span className="text-[#004D66]">|</span>
            <Link
              href="/faq"
              className="hover:text-[#E0F7FC] transition-colors flex items-center gap-1.5"
            >
              <HelpCircle className="w-3.5 h-3.5" />
              <span>Help Center</span>
            </Link>
            <span className="text-[#004D66]">|</span>
            <div className="flex items-center gap-1.5 text-[#E0F7FC]">
              <Phone className="w-3.5 h-3.5 text-[#00ADD8]" />
              <span className="font-bold">Hotline: 1900-6868</span>
            </div>
          </div>
        </div>
      </div>

      {/* 2. Main Navigation Bar Tier (GoLang Blue) */}
      <div
        className={`w-full bg-[#007D9C] border-b border-[#00637C] shadow-md transition-all duration-200 ${
          isScrolled ? "py-2.5 shadow-lg" : "py-3"
        }`}
      >
        <div className="max-w-7xl mx-auto px-4 sm:px-6 flex items-center justify-between gap-4 lg:gap-8">
          {/* Brand Logo & Tag */}
          <div className="flex items-center gap-3 shrink-0">
            <Link
              href="/"
              className="flex items-center gap-2 rounded-xl shadow-xs"
            >
              <Image
                src="/navbar_logo.png"
                alt="GOshop — Official E-commerce Store for Tech Collectors and Developers"
                width={340}
                height={200}
                priority
                className="h-9 sm:h-12 w-auto object-contain"
              />
            </Link>
          </div>

          {/* Center: Omnichannel Search Bar (Desktop) */}
          <div className="hidden md:flex flex-1 max-w-xl mx-auto">
            <SearchAutocomplete recentSearches={recentSearches} />
          </div>

          {/* Right Action Hub: Orders, Notifications, Cart, Account */}
          <div className="flex items-center gap-2 sm:gap-3">
            {/* My Orders — outermost action, visible to everyone */}
            <Link
              href="/account/orders"
              className="flex items-center gap-1.5 p-2 rounded-full text-white hover:text-[#007D9C] hover:bg-[#E6F7FB] cursor-pointer shadow-xs"
              aria-label="My orders"
              title="My Orders"
            >
              <Clipboard className="w-5 h-5" aria-hidden="true" />
            </Link>

            {/* Real-time Notifications */}
            {isAuthenticated && <NotificationPopover isTransparent={false} />}

            {/* Cart Trigger with Live Counter & Subtotal */}
            <button
              type="button"
              onClick={handleCartClick}
              className="flex items-center gap-2.5 p-2 rounded-full text-white hover:text-[#007D9C] hover:bg-[#E6F7FB] cursor-pointer shadow-xs"
              aria-label={`Shopping cart with ${totalCartItems} items`}
              title="Shopping Cart"
            >
              <div className="relative flex items-center justify-center">
                <ShoppingCart className="w-5 h-5" />
                {totalCartItems > 0 && (
                  <span className="absolute -top-3 -right-2 min-w-[18px] h-[18px] px-1 bg-[#C2410C] text-white text-[10px] font-black rounded-full flex items-center justify-center ring-2 ring-[#007D9C] shadow-xs">
                    {totalCartItems > 99 ? "99+" : totalCartItems}
                  </span>
                )}
              </div>
            </button>

            {/* Account / User Menu */}
            {isAuthenticated ? (
              <div ref={userMenuRef} className="relative">
                <button
                  type="button"
                  onClick={() => setUserDropdownOpen(!userDropdownOpen)}
                  className="flex items-center gap-2 p-1 sm:px-2.5 sm:py-1 rounded-full bg-white/10 hover:bg-white/20 border border-white/20 text-white transition-all cursor-pointer"
                  aria-label={`${user?.fullName || user?.email?.split("@")[0] || "User"} account menu`}
                >
                  <div className="w-7 h-7 rounded-full bg-[#BAEAFF] border border-[#5CD4FF] text-[#004D62] font-bold flex items-center justify-center text-xs shadow-xs overflow-hidden">
                    {user?.avatarUrl ? (
                      <img
                        src={getImageUrl(user.avatarUrl)}
                        alt=""
                        className="w-full h-full object-cover"
                      />
                    ) : (
                      <>
                        {user?.fullName ? user.fullName[0].toUpperCase() : "U"}
                      </>
                    )}
                  </div>
                  <div className="hidden sm:flex flex-col text-left">
                    <span className="text-xs font-bold text-white max-w-[90px] truncate leading-tight font-heading">
                      {user?.fullName || user?.email?.split("@")[0]}
                    </span>
                  </div>
                  <ChevronDown className="w-3.5 h-3.5 text-[#BAEAFF] hidden sm:inline" />
                </button>

                {/* Dropdown Menu */}
                {userDropdownOpen && (
                  <div className="absolute right-0 top-full mt-2 w-56 bg-white rounded-2xl shadow-2xl border border-slate-200/90 py-2 z-50 animate-in fade-in slide-in-from-top-2 duration-150 text-slate-900">
                    <div className="px-4 py-2 border-b border-slate-100">
                      <p className="text-xs font-bold text-slate-900 truncate font-heading">
                        {user?.fullName || "Valued Customer"}
                      </p>
                      <p className="text-[11px] text-slate-400 truncate font-body">
                        {user?.email}
                      </p>
                    </div>

                    <div className="py-1">
                      <Link
                        href="/account"
                        onClick={() => setUserDropdownOpen(false)}
                        className="flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-[#E6F7FB] hover:text-[#007D9C] transition-colors"
                      >
                        <User className="w-4 h-4" />
                        <span>My Account Profile</span>
                      </Link>
                      <Link
                        href="/account/orders"
                        onClick={() => setUserDropdownOpen(false)}
                        className="flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-[#E6F7FB] hover:text-[#007D9C] transition-colors"
                      >
                        <Clipboard className="w-4 h-4" />
                        <span>My Orders</span>
                      </Link>
                      <Link
                        href="/account/returns"
                        onClick={() => setUserDropdownOpen(false)}
                        className="flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-[#E6F7FB] hover:text-[#007D9C] transition-colors"
                      >
                        <RotateCcw className="w-4 h-4" />
                        <span>Return Requests</span>
                      </Link>
                    </div>

                    <div className="pt-1 border-t border-slate-100">
                      <button
                        type="button"
                        onClick={handleLogout}
                        className="w-full flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-red-600 hover:bg-red-50 transition-colors text-left cursor-pointer"
                      >
                        <LogOut className="w-4 h-4" />
                        <span>Sign Out</span>
                      </button>
                    </div>
                  </div>
                )}
              </div>
            ) : (
              <div className="flex items-center gap-2">
                <Button
                  asChild
                  variant="secondary"
                  size="sm"
                  className="rounded-full bg-white text-[#007D9C] hover:bg-[#E6F7FB] font-bold px-4 border-0 shadow-xs"
                >
                  <Link href="/login">
                    <User className="w-3.5 h-3.5 text-[#007D9C]" />
                    <span>Sign In</span>
                  </Link>
                </Button>
                <Button
                  asChild
                  variant="outline"
                  size="sm"
                  className="hidden sm:inline-flex rounded-full bg-transparent text-white border-white/40 hover:bg-white/10 hover:text-white"
                >
                  <Link href="/register">Register</Link>
                </Button>
              </div>
            )}

            {/* Mobile Hamburger Toggle */}
            <button
              type="button"
              onClick={() => setMobileMenuOpen(!mobileMenuOpen)}
              className="md:hidden w-9 h-9 rounded-xl flex items-center justify-center text-white hover:bg-white/15 transition-colors cursor-pointer"
              aria-label="Open mobile navigation"
            >
              {mobileMenuOpen ? (
                <X className="w-5 h-5" />
              ) : (
                <Menu className="w-5 h-5" />
              )}
            </button>
          </div>
        </div>
      </div>

      {/* 3. Category Sub-Navigation Bar (Desktop: Soft Ice Cyan) */}
      <div className="hidden md:block bg-[#F0F9FB] border-b border-[#D0EDF5] py-2 px-4 sm:px-6 shadow-2xs relative z-30 overflow-visible">
        <div className="max-w-7xl mx-auto flex items-center justify-between overflow-visible">
          <nav className="flex items-center gap-2 lg:gap-3 flex-wrap overflow-visible">
            <Link
              href="/products"
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-bold bg-[#007D9C] text-white hover:bg-[#00637C] shadow-xs transition-all font-heading shrink-0"
            >
              <span>All Collections</span>
            </Link>

            {navCategories.map((cat, idx) => {
              const Icon = cat.icon;
              const hasSubcategories = Boolean(
                cat.children && cat.children.length > 0,
              );

              return (
                <div
                  key={`${cat.href}-${cat.name}-${idx}`}
                  className="relative group shrink-0"
                >
                  <Link
                    href={cat.href}
                    className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full text-xs font-semibold transition-all font-body ${
                      cat.isHighlight
                        ? "text-[#F26522] hover:bg-orange-50 font-bold"
                        : "text-[#005F73] hover:text-[#007D9C] hover:bg-white/80"
                    }`}
                  >
                    <Icon
                      className={`w-3.5 h-3.5 ${
                        cat.isHighlight ? "text-[#F26522]" : "text-[#007D9C]"
                      }`}
                    />
                    <span>{cat.name}</span>
                    {hasSubcategories && (
                      <ChevronDown className="w-3 h-3 text-[#005F73] group-hover:rotate-180 transition-transform duration-200" />
                    )}
                    {cat.badge && (
                      <span className="text-[9px] font-bold bg-[#BAEAFF] text-[#004D62] px-2 py-0.5 rounded-full">
                        {cat.badge}
                      </span>
                    )}
                  </Link>

                  {/* Mega Dropdown for Subcategories */}
                  {hasSubcategories && (
                    <div className="absolute left-0 top-full pt-1.5 hidden group-hover:block z-50 min-w-[200px] animate-in fade-in-0 zoom-in-95 duration-150">
                      <div className="bg-white rounded-md shadow-xl border border-[#D0EDF5] p-2">
                        <div className="px-2.5 py-1 text-[10px] font-bold text-slate-400 uppercase tracking-wider font-heading">
                          {cat.name}
                        </div>
                        <div className="py-1 space-y-0.5">
                          {cat.children?.map((sub) => (
                            <Link
                              key={sub.href}
                              href={sub.href}
                              className="flex items-center justify-between px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 hover:text-[#007D9C] hover:bg-[#F0F9FB] transition-colors"
                            >
                              <span>{sub.name}</span>
                            </Link>
                          ))}
                        </div>
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </nav>
        </div>
      </div>

      {/* 4. Mobile Navigation Drawer */}
      {mobileMenuOpen && (
        <div className="md:hidden fixed inset-x-0 top-[110px] bottom-0 bg-slate-950/60 backdrop-blur-xs z-50 animate-in fade-in-0">
          <div className="bg-white h-full max-h-[85vh] overflow-y-auto p-5 space-y-4 shadow-2xl border-t border-slate-200">
            {/* Mobile Search */}
            <SearchAutocomplete
              isMobile
              recentSearches={recentSearches}
              onClose={() => setMobileMenuOpen(false)}
            />

            {/* Category Navigation */}
            <div>
              <p className="text-[11px] font-bold text-slate-400 uppercase tracking-wider mb-2 font-heading">
                Shop Collections
              </p>
              <div className="space-y-2">
                {navCategories.map((cat, idx) => {
                  const Icon = cat.icon;
                  return (
                    <div
                      key={`mobile-${cat.href}-${cat.name}-${idx}`}
                      className="space-y-1"
                    >
                      <Link
                        href={cat.href}
                        onClick={() => setMobileMenuOpen(false)}
                        className="p-2.5 rounded-xl bg-slate-50 hover:bg-[#E6F7FB] border border-slate-200/80 flex items-center justify-between text-xs font-bold text-slate-800"
                      >
                        <div className="flex items-center gap-2.5 truncate">
                          <Icon className="w-4 h-4 text-[#00ADD8] shrink-0" />
                          <span className="truncate">{cat.name}</span>
                        </div>
                        {cat.badge && (
                          <span className="text-[9px] font-bold bg-[#BAEAFF] text-[#004D62] px-2 py-0.5 rounded-full shrink-0">
                            {cat.badge}
                          </span>
                        )}
                      </Link>
                      {cat.children && cat.children.length > 0 && (
                        <div className="pl-4 pr-1 py-1 space-y-1">
                          {cat.children.map((sub) => (
                            <Link
                              key={`mobile-sub-${sub.href}`}
                              href={sub.href}
                              onClick={() => setMobileMenuOpen(false)}
                              className="flex items-center justify-between p-2 rounded-lg bg-white border border-slate-100 text-xs font-medium text-slate-600 hover:text-[#007D9C]"
                            >
                              <span>{sub.name}</span>
                              <span className="text-[10px] text-slate-400">
                                ↳
                              </span>
                            </Link>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>

            {/* Quick Links */}
            <div className="pt-2 border-t border-slate-100 space-y-1">
              <Link
                href="/account/orders"
                onClick={() => setMobileMenuOpen(false)}
                className="flex items-center justify-between p-2.5 rounded-xl hover:bg-slate-50 text-xs font-semibold text-slate-700"
              >
                <span className="flex items-center gap-2">
                  <Package className="w-4 h-4 text-slate-400" />
                  <span>Track My Order</span>
                </span>
                <span className="text-slate-400 text-[10px]">GHN Express</span>
              </Link>
              <Link
                href="/faq"
                onClick={() => setMobileMenuOpen(false)}
                className="flex items-center justify-between p-2.5 rounded-xl hover:bg-slate-50 text-xs font-semibold text-slate-700"
              >
                <span className="flex items-center gap-2">
                  <HelpCircle className="w-4 h-4 text-slate-400" />
                  <span>Help Center & FAQ</span>
                </span>
              </Link>
            </div>

            {/* Mobile Auth Action */}
            {!isAuthenticated && (
              <div className="pt-2 border-t border-slate-100 grid grid-cols-2 gap-2">
                <Button
                  asChild
                  variant="default"
                  size="default"
                  onClick={() => setMobileMenuOpen(false)}
                >
                  <Link href="/login">Sign In</Link>
                </Button>
                <Button
                  asChild
                  variant="secondary"
                  size="default"
                  onClick={() => setMobileMenuOpen(false)}
                >
                  <Link href="/register">Create Account</Link>
                </Button>
              </div>
            )}
          </div>
        </div>
      )}
    </header>
  );
}
