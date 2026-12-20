"use client";

import React, { useEffect } from "react";
import { createPortal } from "react-dom";
import { Trash2, X } from "lucide-react";

interface RemoveCartItemModalProps {
  open: boolean;
  itemName: string;
  isRemoving?: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}

export function RemoveCartItemModal({
  open,
  itemName,
  isRemoving = false,
  onCancel,
  onConfirm,
}: RemoveCartItemModalProps) {
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !isRemoving) {
        onCancel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, isRemoving, onCancel]);

  if (!open || typeof document === "undefined") return null;

  return createPortal(
    <div
      className="fixed inset-0 z-[100] flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="remove-cart-item-title"
      onClick={() => {
        if (!isRemoving) onCancel();
      }}
    >
      <div
        className="w-full max-w-sm bg-white rounded-[10px] border border-[#E5E5E5] shadow-2xl p-5 space-y-4"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-1">
            <div className="w-9 h-9  text-red-600 flex items-center justify-center shrink-0">
              <Trash2 className="w-4 h-4" aria-hidden="true" />
            </div>
            <h3
              id="remove-cart-item-title"
              className="text-base font-semibold text-slate-900 font-heading"
            >
              Remove Item?
            </h3>
          </div>
          <button
            type="button"
            onClick={onCancel}
            disabled={isRemoving}
            aria-label="Close confirmation dialog"
            className="p-1 rounded-md text-slate-400 hover:text-slate-700 hover:bg-slate-100 transition-colors cursor-pointer disabled:opacity-50"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <p className="text-sm text-slate-600 leading-relaxed font-body">
          Are you sure you want to remove{" "}
          <span className="font-semibold text-slate-900">{itemName}</span> from
          your shopping cart?
        </p>

        <div className="flex items-center justify-end gap-2.5 pt-1">
          <button
            type="button"
            onClick={onCancel}
            disabled={isRemoving}
            className="px-4 py-2 rounded-[6px] border border-slate-200 bg-white hover:bg-slate-50 text-sm font-semibold text-slate-700 transition-colors cursor-pointer disabled:opacity-50"
          >
            Keep Item
          </button>
          <button
            type="button"
            onClick={onConfirm}
            disabled={isRemoving}
            className="px-4 py-2 rounded-[6px] bg-red-600 hover:bg-red-700 text-white text-sm font-semibold transition-colors cursor-pointer disabled:opacity-60 font-heading"
          >
            {isRemoving ? "Removing..." : "Remove"}
          </button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
