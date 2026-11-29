import { expect, test } from "bun:test";

const page = await Bun.file(new URL("../src/pages/create/index.tsx", import.meta.url)).text();
const settings = await Bun.file(new URL("../src/pages/settings/index.tsx", import.meta.url)).text();
const guide = await Bun.file(new URL("../src/pages/create/model-connection-guide.tsx", import.meta.url)).text();

test("创作首页不再常驻模型接入提示条", () => {
    // 首页不再常驻黄色胶囊提示，避免像牛皮癣一样压在输入框上方。
    expect(page).not.toContain("先连接一个模型：填好 Base URL 与 API Key 后即可生成");
    expect(page).toContain("onMissingConfig: () => navigateToSettings({ continueCreation: true })");
});

test("进入模型配置页后按需弹出接入引导", () => {
    expect(settings).toContain('import { ModelConnectionGuide } from "../create/model-connection-guide"');
    expect(settings).toContain("<ModelConnectionGuide");
    expect(settings).toContain("if (!shouldPromptContinue || !customChannelsEnabled || channelsReady) return;");
});

test("模型接入弹窗说明要准备三项配置", () => {
    expect(guide).toContain("先连接一个模型");
    expect(guide).toContain("Base URL");
    expect(guide).toContain("API Key");
    expect(guide).toContain("模型名称");
    expect(guide).toContain("开始配置");
});
