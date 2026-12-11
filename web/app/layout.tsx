import type { Metadata } from "next";
import { ClientErrorReporter, ErrorBoundary } from "@/components/system/ClientErrorReporter";
import "./design-system.css";
import "./workbench.css";

export const metadata: Metadata = {
  title: "天罚 · 自主漏洞挖掘平台",
  description: "天道有衡，罪漏必罚。在明确授权范围内自主探索资产与漏洞线索，保留可复核的证据、复测与报告。",
  other: { "page-type": "software", "site-kind": "software" },
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="zh-CN" data-type="software">
      <head>
        <script
          dangerouslySetInnerHTML={{
            __html:
              "(function(){try{var t=localStorage.getItem('wb-theme');if(t!=='light'&&t!=='dark')t='dark';document.documentElement.dataset.wbTheme=t;document.documentElement.style.colorScheme=t;}catch(e){document.documentElement.dataset.wbTheme='dark';}})();",
          }}
        />
      </head>
      <body>
        <ClientErrorReporter />
        <ErrorBoundary>{children}</ErrorBoundary>
      </body>
    </html>
  );
}

