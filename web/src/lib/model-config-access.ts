import { isHostedBuild } from "@/lib/hosted-build";

/**
 * 当前账号能否写入模型配置。
 *
 * 托管形态有两种装配：
 * - 平台渠道：配置整个进程共用一份，只有管理员能写，普通账号拿的是裁剪目录；
 * - BYOK：开放自建渠道后，每个账号写的是自己那份配置，不会影响别人。
 *
 * 读取不受影响：两种形态下前端都从同一个接口拿"能选什么"。
 */
export function canPersistModelConfig(
    role: "admin" | "user" | null | undefined,
    customChannelsEnabled = false,
) {
    if (!isHostedBuild()) return true;
    if (customChannelsEnabled) return Boolean(role);
    return role === "admin";
}
