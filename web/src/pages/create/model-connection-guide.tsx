import { type ReactNode } from "react";
import { Button } from "antd";
import { ArrowRight, Boxes, KeyRound, Link2, Sparkles, type LucideIcon } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal/app-modal";

/**
 * 首次生成前的模型接入引导。
 *
 * 它只在用户点“连接模型”时出现：把说明放在一个主动打开的弹窗里，而不是常驻在
 * 输入框上方。渠道页本身仍然负责真正的保存与校验，这里只解释要准备什么。
 */
export function ModelConnectionGuide({ open, onClose, onConfigure }: { open: boolean; onClose: () => void; onConfigure?: () => void }) {
    return (
        <AppModal
            open={open}
            centered
            width={520}
            onCancel={onClose}
            footer={null}
            rootClassName="model-connection-guide-modal"
            title={
                <span className="flex items-center gap-2 text-[16px] font-semibold">
                    <Sparkles className="size-4 text-[var(--color-status-warning)]" aria-hidden />
                    先连接一个模型
                </span>
            }
        >
            <p className="text-[13px] leading-6 text-foreground/55">生成前需要先接入你自己的模型服务。配置一次，之后的图片、视频和文本创作都会复用它。</p>
            <div className="mt-4 grid gap-2.5">
                <GuideStep icon={Link2} title="Base URL">
                    模型服务的接口地址，通常是 <code className="rounded bg-foreground/[.06] px-1.5 py-0.5 text-[11px]">https://…/v1</code>，不是服务商官网首页。
                </GuideStep>
                <GuideStep icon={KeyRound} title="API Key">
                    服务商控制台生成的密钥。它只保存在你的工作区里，用来调用这个渠道。
                </GuideStep>
                <GuideStep icon={Boxes} title="模型名称">
                    填写型号，或点“拉取模型”从渠道目录里选择，再设为默认模型即可开始生成。
                </GuideStep>
            </div>
            <div className="mt-5 flex flex-wrap items-center justify-end gap-2">
                {onConfigure ? (
                    <>
                        <Button onClick={onClose}>稍后配置</Button>
                        <Button type="primary" onClick={onConfigure} icon={<ArrowRight className="size-4" />} iconPlacement="end">
                            去配置模型
                        </Button>
                    </>
                ) : (
                    <Button type="primary" onClick={onClose} icon={<ArrowRight className="size-4" />} iconPlacement="end">
                        开始配置
                    </Button>
                )}
            </div>
        </AppModal>
    );
}

function GuideStep({ icon: Icon, title, children }: { icon: LucideIcon; title: string; children: ReactNode }) {
    return (
        <div className="flex gap-3 rounded-xl border border-border/70 bg-surface-secondary px-3.5 py-3">
            <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-foreground/[.06] text-foreground/65" aria-hidden>
                <Icon className="size-4" />
            </span>
            <div className="min-w-0">
                <p className="text-[13px] font-medium text-foreground">{title}</p>
                <p className="mt-0.5 text-[12px] leading-5 text-foreground/50">{children}</p>
            </div>
        </div>
    );
}
