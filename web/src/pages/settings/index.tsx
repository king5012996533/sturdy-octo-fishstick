import { App, Button } from "antd";
import { ArrowLeft, Bot, RadioTower, UserRound } from "lucide-react";
import { Suspense, useEffect, useLayoutEffect, useMemo, useState, type ReactNode } from "react";
import { useNavigate, useSearchParams } from "react-router";

import { useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { LazyHostedAccountCenter } from "@/lib/hosted-module-loader";
import { AgentConnectionCard } from "./agent-connection-card";
import { ChannelSettingsPane, channelValidationError, focusInvalidChannelField, isChannelReady } from "./channel-settings-pane";
import { ModelConnectionGuide } from "../create/model-connection-guide";
import { ModelDefaultGrid } from "./model-default-grid";

import "./account-center.css";

type ConfigSectionKey = "channels" | "models" | "mcp" | "account";

const HostedAccountCenter = LazyHostedAccountCenter;

const configSections: Array<{ key: ConfigSectionKey; label: string; description: string; icon: ReactNode }> = [{ key: "channels", label: "个人渠道", description: "模型服务与个人工作流", icon: <RadioTower className="size-4" /> }];

const configSectionKeys: ConfigSectionKey[] = ["channels", "models", "mcp", "account"];

export function isConfigSection(value: string | null): value is ConfigSectionKey {
    return configSectionKeys.some((key) => key === value);
}

export default function SettingsPage() {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const requestedSection = searchParams.get("section");
    const customChannelsEnabled = useUserStore((state) => state.features.customChannelsEnabled);
    // 平台托管关闭自建渠道后，落脚点必须停在只读的模型选择上：
    // 停在用户渠道表单等于让用户以为"模型要自己填地址和密钥"。
    const fallbackSection: ConfigSectionKey = customChannelsEnabled ? "channels" : "models";
    const initialSection = isConfigSection(requestedSection) ? requestedSection : fallbackSection;
    const [activeTab, setActiveTab] = useState<ConfigSectionKey>(initialSection);
    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const shouldPromptContinue = searchParams.get("continue") === "1";
    const [modelGuideOpen, setModelGuideOpen] = useState(false);
    const channelsReady = useMemo(() => effectiveConfig.channels.some(isChannelReady), [effectiveConfig]);
    // 从创作页点“连接模型”进来时，用户还没填过任何可用渠道：把说明放在真正
    // 要填的表单上方，而不是留在创作首页当常驻提示条。
    useEffect(() => {
        if (!shouldPromptContinue || !customChannelsEnabled || channelsReady) return;
        setModelGuideOpen(true);
    }, [channelsReady, customChannelsEnabled, shouldPromptContinue]);
    const userChannels = config.channels.filter((channel) => channel.scope !== "system");
    // 托管 BYOK 形态下，账户页与渠道配置都在这一页：用户既要能填自己的 Key，
    // 也要能查到用量与协议留痕，不能因为开了渠道入口就把账户页挤掉。
    // BYOK 站不卖积分，平台托管形态仍保留余额入口，因此标签按形态区分。
    const accountSection = useMemo(() => ({ key: "account" as const, label: customChannelsEnabled ? "账户" : "账户与积分", description: "资料、用量与协议留痕", icon: <UserRound className="size-4" /> }), [customChannelsEnabled]);
    const visibleConfigSections = useMemo(() => {
        const sections = customChannelsEnabled ? configSections : configSections.filter((section) => section.key !== "channels");
        return HostedAccountCenter ? [...sections, { key: "mcp" as const, label: "Agent 接入", description: "授权 Claude Code、Codex 等外部 Agent", icon: <Bot className="size-4" /> }, accountSection] : sections;
    }, [accountSection, customChannelsEnabled]);

    const isVisibleConfigSection = (value: string | null): value is ConfigSectionKey => isConfigSection(value) && visibleConfigSections.some((section) => section.key === value);

    useLayoutEffect(() => {
        document.body.classList.add("app-user-overlays");
        return () => document.body.classList.remove("app-user-overlays");
    }, []);

    useEffect(() => {
        if (isVisibleConfigSection(requestedSection)) {
            setActiveTab(requestedSection);
            return;
        }
        setActiveTab((current) => (visibleConfigSections.some((section) => section.key === current) ? current : fallbackSection));
    }, [customChannelsEnabled, fallbackSection, requestedSection, visibleConfigSections]);

    const selectSection = (section: ConfigSectionKey) => {
        setActiveTab(section);
        const next = new URLSearchParams(searchParams);
        next.set("section", section);
        setSearchParams(next, { replace: true });
    };

    const finishConfig = () => {
        const invalidChannel = customChannelsEnabled ? userChannels.find((channel) => channelValidationError(channel)) : undefined;
        if (invalidChannel) {
            selectSection("channels");
            message.warning(`${invalidChannel.name || "未命名渠道"}：${channelValidationError(invalidChannel)}`);
            focusInvalidChannelField(invalidChannel);
            return;
        }
        if (!effectiveConfig.channels.some(isChannelReady)) {
            selectSection("channels");
            message.error(customChannelsEnabled ? (shouldPromptContinue ? "请先完成至少一个渠道的 Base URL、API Key 和模型配置" : "当前没有可用渠道，请先完成连接信息和模型配置") : "当前没有可用的系统模型，请联系管理员配置系统渠道");
            return;
        }
        message.success("配置已保存，正在返回创作页面");
        navigate(-1);
    };

    // 托管形态没有任何用户可配置项：模型与执行凭证都在平台侧，这里换成账户页，
    // 让"去配置模型"这个入口落到一个能回答"我用了多少"的地方，而不是一个空表单。
    if (HostedAccountCenter && !customChannelsEnabled && requestedSection !== "mcp") {
        return (
            <Suspense fallback={null}>
                <HostedAccountCenter />
            </Suspense>
        );
    }

    const panes: Record<ConfigSectionKey, ReactNode> = {
        channels: (
            <SettingsPane>
                <ChannelSettingsPane />
                <div className="settings-section mt-4">
                    <div className="settings-pane-header">
                        <div className="min-w-0">
                            <h2>模型选择</h2>
                        </div>
                    </div>
                    <ModelDefaultGrid config={effectiveConfig} onChange={(key, model) => updateConfig(key, model)} />
                </div>
            </SettingsPane>
        ),
        account: HostedAccountCenter ? (
            <Suspense fallback={null}>
                <HostedAccountCenter />
            </Suspense>
        ) : null,
        mcp: HostedAccountCenter ? (
            <SettingsPane>
                <div className="mx-auto w-full max-w-[820px] pb-10">
                    <AgentConnectionCard />
                </div>
            </SettingsPane>
        ) : null,
        models: (
            <SettingsPane>
                <div className="settings-pane-header">
                    <div className="min-w-0">
                        <h2>模型选择</h2>
                        <p>{customChannelsEnabled ? "按领域选择默认模型；模型能力与请求协议在渠道“模型与能力”中配置。" : "模型由平台统一提供，按领域选择默认模型即可。"}</p>
                    </div>
                </div>
                <div className="settings-section">
                    <ModelDefaultGrid config={effectiveConfig} onChange={(key, model) => updateConfig(key, model)} onOpenChannels={customChannelsEnabled ? () => selectSection("channels") : undefined} />
                </div>
            </SettingsPane>
        ),
    };

    return (
        <main className="settings-page app-workspace-page app-user-workspace flex h-full min-h-0 flex-col text-foreground">
            <ModelConnectionGuide open={modelGuideOpen} onClose={() => setModelGuideOpen(false)} />
            {shouldPromptContinue ? (
                <div className="settings-topbar shrink-0">
                    <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
                        <Button icon={<ArrowLeft className="size-4" />} onClick={() => navigate(-1)}>
                            返回创作
                        </Button>
                        <Button type="primary" onClick={finishConfig}>
                            保存并返回
                        </Button>
                    </div>
                </div>
            ) : null}
            <div className="settings-library-frame flex min-h-0 flex-1 flex-col md:flex-row">
                <section className="settings-content flex min-h-0 min-w-0 flex-1 flex-col">
                    <div className="app-workspace-scroll min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-4 md:px-6 md:py-5">
                        <div className="settings-pane-root mx-auto w-full max-w-none">{panes[activeTab]}</div>
                    </div>
                </section>
            </div>
        </main>
    );
}

function SettingsPane({ children, fill = false }: { children: ReactNode; fill?: boolean }) {
    return <div className={fill ? "settings-pane h-full" : "settings-pane"}>{children}</div>;
}
