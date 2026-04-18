"use client";

import { Variants } from "framer-motion";

/** iOS-style spring — snappy interactions */
export const springSnappy = { type: "spring", stiffness: 400, damping: 30 } as const;
/** iOS-style spring — gentle panels/modals */
export const springGentle = { type: "spring", stiffness: 280, damping: 35 } as const;
/** Elastic emphasis */
export const springBouncy = { type: "spring", stiffness: 500, damping: 25, mass: 0.8 } as const;

export const fadeInUp: Variants = {
  hidden:  { opacity: 0, y: 24 },
  visible: { opacity: 1, y: 0, transition: { ...springGentle } },
};

export const fadeIn: Variants = {
  hidden:  { opacity: 0 },
  visible: { opacity: 1, transition: { duration: 0.25 } },
};

export const scaleIn: Variants = {
  hidden:  { opacity: 0, scale: 0.92 },
  visible: { opacity: 1, scale: 1, transition: { ...springSnappy } },
};

export const slideInRight: Variants = {
  hidden:  { opacity: 0, x: 24 },
  visible: { opacity: 1, x: 0, transition: { ...springGentle } },
};

export const staggerContainer: Variants = {
  hidden:  { opacity: 0 },
  visible: { opacity: 1, transition: { staggerChildren: 0.07, delayChildren: 0.1 } },
};

export const staggerItem: Variants = {
  hidden:  { opacity: 0, y: 20 },
  visible: { opacity: 1, y: 0, transition: { ...springGentle } },
};

export const pageTransition: Variants = {
  initial: { opacity: 0, y: 12 },
  animate: { opacity: 1, y: 0,  transition: { ...springGentle } },
  exit:    { opacity: 0, y: -8, transition: { duration: 0.2 } },
};

export const overlayVariants: Variants = {
  hidden:  { opacity: 0 },
  visible: { opacity: 1, transition: { duration: 0.2 } },
  exit:    { opacity: 0, transition: { duration: 0.15 } },
};

export const modalVariants: Variants = {
  hidden:  { opacity: 0, scale: 0.95, y: 16 },
  visible: { opacity: 1, scale: 1,    y: 0,  transition: { ...springSnappy } },
  exit:    { opacity: 0, scale: 0.95,         transition: { duration: 0.15 } },
};
