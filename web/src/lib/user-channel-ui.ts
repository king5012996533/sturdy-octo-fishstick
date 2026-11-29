/**
 * 用户端是否可能出现「自建渠道」界面。
 *
 * 托管实例默认关闭自建渠道：平台持有上游凭证与计费，用户可自建渠道就意味着
 * 可以直连上游绕过计费。但运营可以显式打开这个开关，把实例切成 BYOK 形态：
 * 每个账号配置自己的渠道与密钥，出网走用户自己的额度，平台不扣积分。
 *
 * 因此这里只看运行时开关，不再按构建期写死。关闭时入口不渲染，打开时按账号
 * 各自保存一份配置；两种形态共用同一份前端代码。
 */
export function userChannelConfigVisible(customChannelsEnabled: boolean) {
    return customChannelsEnabled;
}
