import { lazy, type ComponentType, type LazyExoticComponent, type ReactNode } from "react";

type HostedModule = Record<string, unknown>;
type HostedModuleLoader = () => Promise<HostedModule>;
type HostedModuleMap = Record<string, HostedModuleLoader>;
type EmptyProps = Record<string, never>;

// 这些 glob 只负责把托管模块接进私有 SaaS 构建。公开导出会物理删除对应目录，
// glob 因此变成空对象；共享壳不需要为公开版维护一套分支源码。
const hostedAuthModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../features/hosted-auth/index.ts") as HostedModuleMap) : {};
const hostedAdminModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../features/admin-console/index.ts") as HostedModuleMap) : {};
const hostedRequireAdminModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../features/admin-console/require-admin.tsx") as HostedModuleMap) : {};
const hostedWalletModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../pages/wallet/index.tsx") as HostedModuleMap) : {};
const hostedSupportModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../pages/support/index.tsx") as HostedModuleMap) : {};
const hostedShowcaseListModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../features/model-showcase/model-showcase-list-page.tsx") as HostedModuleMap) : {};
const hostedShowcaseDetailModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../features/model-showcase/model-showcase-detail-page.tsx") as HostedModuleMap) : {};
const hostedAccountCenterModules = __BEEFTV_HOSTED_AUTH__ ? (import.meta.glob("../pages/settings/hosted-account-center.tsx") as HostedModuleMap) : {};

function lazyExport<TProps>(modules: HostedModuleMap, exportName: string): LazyExoticComponent<ComponentType<TProps>> | null {
    const loader = Object.values(modules)[0];
    if (!loader) return null;
    return lazy(async () => {
        const module = await loader();
        const component = module[exportName];
        if (!component) throw new Error(`托管模块缺少导出：${exportName}`);
        return { default: component as ComponentType<TProps> };
    });
}

export const LazyHostedAuthGate = lazyExport<{ children: ReactNode }>(hostedAuthModules, "HostedAuthGate");
export const LazyHostedAuthSidebarFooter = lazyExport<{ collapsed: boolean }>(hostedAuthModules, "HostedAuthSidebarFooter");
export const LazyHostedAuthTopbarAccount = lazyExport<EmptyProps>(hostedAuthModules, "HostedAuthTopbarAccount");
export const LazyHostedAdminConsole = lazyExport<EmptyProps>(hostedAdminModules, "AdminConsolePage");
export const LazyHostedRequireAdmin = lazyExport<{ children: ReactNode }>(hostedRequireAdminModules, "RequireAdmin");
export const LazyHostedWalletPage = lazyExport<EmptyProps>(hostedWalletModules, "WalletPage");
export const LazyHostedSupportPage = lazyExport<EmptyProps>(hostedSupportModules, "SupportPage");
export const LazyHostedShowcaseListPage = lazyExport<EmptyProps>(hostedShowcaseListModules, "ModelShowcaseListPage");
export const LazyHostedShowcaseDetailPage = lazyExport<EmptyProps>(hostedShowcaseDetailModules, "ModelShowcaseDetailPage");
export const LazyHostedAccountCenter = lazyExport<EmptyProps>(hostedAccountCenterModules, "default");
