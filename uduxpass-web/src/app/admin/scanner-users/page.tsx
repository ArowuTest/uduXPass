"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { Spinner } from "@/components/ui";

export default function AdminScannerUsersRedirectPage() {
  const router = useRouter();

  useEffect(() => {
    router.replace("/admin/scanners");
  }, [router]);

  return (
    <div className="min-h-screen flex items-center justify-center">
      <Spinner className="w-8 h-8" />
    </div>
  );
}
