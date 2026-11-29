import { PanelLeftClose, PanelLeftOpen, Settings2 } from "lucide-react";
import { Link, useLocation, useSearchParams } from "react-router";

import { WorkspaceTopBarExtensionSlot } from "@/components/layout/workspace-top-bar-extension";
import { userChannelConfigVisible } from "@/lib/user-channel-ui";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";

const PAGE_TITLES: Record<string, string> = {
    home: "创作",
    create: "创作",
    projects: "短剧 Agent",
    canvas: "自由画布",
    assets: "资产",
    skills: "技能",
    plugins: "插件",
    settings: "设置",
    wallet: "积分中心",
    support: "帮助与反馈",
};

/** Compatibility workspace chrome retained for non-canvas routes. Canvas owns its own top bar. */
export function WorkspaceTopBar({ sidebarOpen, onToggleSidebar }: { sidebarOpen: boolean; onToggleSidebar: () => void }) {
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const customChannelsEnabled = useUserStore((state) => state.features.customChannelsEnabled);
    const { pathname } = useLocation();
    const [searchParams] = useSearchParams();
    const slug = pathname.split("/").filter(Boolean)[0];
    // 托管平台渠道模式下 /settings 就是用户中心；BYOK 模式里这一页首先是模型配置，
    // 账户信息退到同一页的「账户与积分」，面包屑必须跟着实际入口走。
    const settingsSection = searchParams.get("section");
    const pageTitle =
        slug === "settings" && __BEEFTV_HOSTED_AUTH__ ? (settingsSection === "mcp" ? "Agent 接入" : settingsSection === "account" ? "用户中心" : customChannelsEnabled ? "模型配置" : "用户中心") : slug ? PAGE_TITLES[slug] || brandName : PAGE_TITLES.home;
    const isHome = pathname === "/";

    return (
        <header className="app-workspace-topbar">
            <button type="button" className="app-workspace-mobile-menu app-workspace-topbar-icon-button" aria-label={sidebarOpen ? "收起侧栏" : "展开侧栏"} onClick={onToggleSidebar}>
                {sidebarOpen ? <PanelLeftClose className="size-4" /> : <PanelLeftOpen className="size-4" />}
            </button>
            {!isHome ? (
                <nav className="app-workspace-topbar-breadcrumb" aria-label="当前位置">
                    <Link to="/" className="font-medium text-foreground/65 transition-colors hover:text-foreground">
                        {brandName}
                    </Link>
                    <span aria-hidden="true">/</span>
                    <span className="truncate font-medium text-foreground">{pageTitle}</span>
                </nav>
            ) : (
                <span className="app-workspace-topbar-spacer" />
            )}
            <WorkspaceTopBarExtensionSlot />
            <div className="app-workspace-topbar-actions">
                {userChannelConfigVisible(customChannelsEnabled) ? (
                    <Link to="/settings?section=channels" className="app-workspace-topbar-utility">
                        <Settings2 />
                        <span>模型配置</span>
                    </Link>
                ) : null}
            </div>
        </header>
    );
}
