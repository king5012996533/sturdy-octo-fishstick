import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(import.meta.dir, "..");

/** 递归收集 src 下的源码文件，用于确认运营后台没有散落到别处。 */
function sourceFiles(directory: string): string[] {
    return readdirSync(directory).flatMap((entry) => {
        const path = join(directory, entry);
        if (statSync(path).isDirectory()) return sourceFiles(path);
        return /\.(ts|tsx)$/.test(entry) ? [path] : [];
    });
}

describe("admin console boundary", () => {
    test("运营后台接口只由 feature 目录调用，其他源码不得直接打 /api/admin", () => {
        const offenders = sourceFiles(resolve(root, "src"))
            .filter((path) => !path.startsWith(resolve(root, "src/features/admin-console")))
            .filter((path) => readFileSync(path, "utf8").includes('"/admin/'));
        expect(offenders.map((path) => path.replace(`${root}/`, ""))).toEqual([]);
    });

    test("路由只在构建期开关打开时引用运营后台", () => {
        const router = readFileSync(resolve(root, "src/router.tsx"), "utf8");
        // 路由只拿加载器导出的组件：后台目录被公开导出删掉后，组件为 null，路由不注册。
        expect(router).toContain("LazyHostedAdminConsole");
        expect(router).toContain("LazyHostedRequireAdmin");
        expect(router).not.toContain("@/features/admin-console");
        const loader = readFileSync(resolve(root, "src/lib/hosted-module-loader.ts"), "utf8");
        expect(loader).toContain('import.meta.glob("../features/admin-console/index.ts")');
    });

    test("侧边栏入口要求管理员角色，且不直接引用后台模块", () => {
        const sidebar = readFileSync(resolve(root, "src/components/layout/workspace-sidebar-nav.tsx"), "utf8");
        // 本地拥有者角色也是 admin，所以必须同时要求托管开关，否则桌面端会指向不存在的路由。
        expect(sidebar).toContain('__BEEFTV_HOSTED_AUTH__ && user?.role === "admin"');
        // 入口只做跳转：直接 import 会把整个后台打进本地产物。
        expect(sidebar).not.toContain('import("@/features/admin-console")');
    });

    test("渠道配置面只能由运行时开关打开：托管默认关闭，BYOK 实例显式开启", () => {
        for (const file of ["src/components/layout/workspace-sidebar-nav.tsx", "src/components/layout/workspace-top-bar.tsx", "src/components/layout/workspace-command-palette.tsx"]) {
            const source = readFileSync(resolve(root, file), "utf8");
            // 入口必须走 userChannelConfigVisible：托管实例默认关闭自建渠道，
            // 直接按"非本地就显示"会让平台渠道形态的前台重新长出"模型配置"。
            expect(source).toContain("userChannelConfigVisible(");
        }
        const gate = readFileSync(resolve(root, "src/lib/user-channel-ui.ts"), "utf8");
        // 不再按构建期写死 false：BYOK 实例要能打开，而默认值由托管功能开关兜住。
        expect(gate).not.toContain("__BEEFTV_HOSTED_AUTH__");
        expect(gate).toContain("return customChannelsEnabled;");
        const settings = readFileSync(resolve(root, "src/pages/settings/index.tsx"), "utf8");
        // 平台渠道形态仍然整页是账户页；BYOK 形态才把渠道表单放出来，并保留账户标签页。
        expect(settings).toContain("LazyHostedAccountCenter");
        expect(settings).not.toContain("./hosted-account-center");
        expect(settings).toContain("if (HostedAccountCenter && !customChannelsEnabled)");
        expect(settings).toContain("accountSection");
    });

    test("模型编辑弹窗打开时回填表单，避免必填项为空导致无法保存", () => {
        const source = readFileSync(resolve(root, "src/features/admin-console/channels-pane.tsx"), "utf8");
        // 弹窗带 destroyOnHidden：每次打开都是新表单实例。历史上编辑入口只 setModelEditor，
        // 结果是"平台模型标识"为空、保存必然被必填校验拦下。
        expect(source).toContain("openModelEditor(record)");
        expect(source).toMatch(/const openModelEditor = \(model\?: AdminChannelModel\) => \{[\s\S]*?modelForm\.setFieldsValue\(/);
    });

    test("后台模块不引用本地工作区仓储，避免两套持久化混用", () => {
        for (const file of ["api.ts", "channels-pane.tsx", "features-pane.tsx", "policy-pane.tsx"]) {
            const source = readFileSync(resolve(root, "src/features/admin-console", file), "utf8");
            expect(source).not.toMatch(/local-workspace-repository|localforage|use-config-store/);
        }
    });
});
