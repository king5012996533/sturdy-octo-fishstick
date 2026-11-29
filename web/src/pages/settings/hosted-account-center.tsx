import { AccountCenter } from "./account-center";

/**
 * 托管形态的 /settings 落脚页。
 *
 * 只在 SaaS 构建里被动态加载；自托管（BYOK）构建不会产出这个 chunk，
 * 账户、积分与登录相关的前端代码因此不进入开源产物。
 */
export default function HostedAccountCenter() {
    return (
        // is-account-center 把内容区底色压到页面底色：账号页的卡片是白色的，
        // 卡面同色的话整页只剩描边，六张卡糊成一片表格。
        <main className="settings-page is-account-center app-workspace-page app-user-workspace flex h-full min-h-0 flex-col text-foreground">
            <div className="app-workspace-scroll min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-6 md:px-6">
                <AccountCenter />
            </div>
        </main>
    );
}
