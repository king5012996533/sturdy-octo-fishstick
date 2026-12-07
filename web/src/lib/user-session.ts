import { localForageStorage } from "@/lib/localforage-storage";
import { normalizeLocalAsset, normalizeLocalCanvasProject } from "@/lib/local-workspace-migration";
import { appQueryClient } from "@/lib/query-client";
import { getActiveUserScope, scopedLocalStorage, setActiveUserScope } from "@/lib/user-scope";
import { CANVAS_HISTORY_STORE_KEY, useCanvasHistoryStore } from "@/stores/canvas/use-canvas-history-store";
import { CANVAS_STORE_KEY, flushCanvasStorePersistence, useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { ASSET_STORE_KEY, flushAssetStorePersistence, useAssetStore } from "@/stores/use-asset-store";
import { CONFIG_STORE_KEY, defaultConfig, isBuiltinBeefAPIChannel, isSystemProxyBaseUrl, normalizeConfigSnapshot, useConfigStore, type AiConfig } from "@/stores/use-config-store";
import { CREATION_PREFERENCES_STORE_KEY, useCreationPreferencesStore } from "@/stores/use-creation-preferences-store";
import { PLUGIN_STORE_KEY, usePluginStore } from "@/stores/use-plugin-store";
import { defaultFeatureAvailability, useUserStore } from "@/stores/use-user-store";
import type { WorkspaceBootstrapPayload } from "@/services/api/workspace";
import { setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import { withGenerationConsumersPaused } from "@/services/generation-consumer-lifecycle";

/**
 * Hydrate the one implicit local workspace. This is deliberately not an auth
 * session: it only selects the persistence namespace and restores local stores.
 */
export async function applyUserSession(payload: WorkspaceBootstrapPayload) {
    // 换账号/换工作区之前先把旧的结果写入者中止并排空，避免旧素材被写进新命名空间。
    return withGenerationConsumersPaused(() => hydrateLocalWorkspace(payload));
}

async function hydrateLocalWorkspace(payload: WorkspaceBootstrapPayload) {
    useUserStore.getState().setHydrated(false);
    setWorkspaceCapabilitySnapshot({
        contractVersion: payload.contractVersion,
        profile: "local",
        capabilities: payload.capabilities,
    });

    try {
        await Promise.all([flushCanvasStorePersistence(), flushAssetStorePersistence()]);
        // 换账号/换工作区时把上一个 scope 的查询缓存整个丢掉。查询键已经在哈希层带了 scope
        // （见 query-client），这里清一次是为了不让旧账号的数据继续留在内存里。
        if (getActiveUserScope() !== payload.workspace.id) appQueryClient.clear();
        setActiveUserScope(payload.workspace.id);

        const [persistedCanvas, persistedCanvasHistory, persistedAssets, persistedPlugins] = await Promise.all([
            localForageStorage.getItem(CANVAS_STORE_KEY),
            localForageStorage.getItem(CANVAS_HISTORY_STORE_KEY),
            localForageStorage.getItem(ASSET_STORE_KEY),
            localForageStorage.getItem(PLUGIN_STORE_KEY),
        ]);
        const persistedConfig = scopedLocalStorage.getItem(CONFIG_STORE_KEY);
        const persistedCreationPreferences = scopedLocalStorage.getItem(CREATION_PREFERENCES_STORE_KEY);

        usePluginStore.setState({ hydrated: false, runtimeStatuses: {}, pluginStates: {} });
        useUserStore.getState().setUser(payload.user);
        useUserStore.getState().setStorageMode("local");
        useUserStore.getState().setRuntimeLimits(payload.runtimeLimits);
        useUserStore.getState().setFeatures({ ...defaultFeatureAvailability, ...payload.features });

        await Promise.all([
            useCanvasStore.persist.rehydrate(),
            useCanvasHistoryStore.persist.rehydrate(),
            useAssetStore.persist.rehydrate(),
            useConfigStore.persist.rehydrate(),
            usePluginStore.persist.rehydrate(),
            useCreationPreferencesStore.persist.rehydrate(),
        ]);

        useConfigStore.getState().replaceConfig(localWorkspaceConfig(useConfigStore.getState().config));
        useCanvasStore.setState((state) => ({ projects: state.projects.map(normalizeLocalCanvasProject) }));
        useAssetStore.setState((state) => ({ assets: state.assets.map(normalizeLocalAsset) }));

        // Zustand keeps the previous in-memory value when a scoped snapshot is
        // absent, so every empty local namespace must be reset explicitly.
        if (!persistedCanvas) useCanvasStore.setState({ projects: [] });
        if (!persistedCanvasHistory) useCanvasHistoryStore.setState({ deletedProjects: [] });
        if (!persistedAssets) useAssetStore.setState({ assets: [] });
        if (!persistedPlugins) usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
        if (!persistedCreationPreferences) useCreationPreferencesStore.setState({ preferences: {} });
        if (!persistedConfig) useConfigStore.getState().replaceConfig(localWorkspaceConfig(defaultConfig));
    } finally {
        useUserStore.getState().setHydrated(true);
    }
}

/** Strip legacy hosted channel snapshots before local provider config is used. */
export function localWorkspaceConfig(config: AiConfig): AiConfig {
    return normalizeConfigSnapshot({
        config: {
            ...config,
            channels: config.channels.filter(
                (channel) =>
                    channel.scope !== "system"
                    && !isSystemProxyBaseUrl(channel.baseUrl)
                    // 本地/桌面版是 BYOK：不展示商业站的内置托管渠道。
                    && !isBuiltinBeefAPIChannel(channel),
            ),
            runningHub: { ...defaultConfig.runningHub },
        },
    }).config;
}
