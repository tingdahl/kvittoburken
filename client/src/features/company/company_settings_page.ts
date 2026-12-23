import { PanelHandler } from "@tingdahl/tsutils/ui";
import { I18n } from "../../core/i18n.js";
import { CompanyManager } from "./company_manager.js";
import { showConfirmationDialog, dateStringFromDateNumber, runWithBusy, escapeHtml } from "../../core/utils.js";
import {
    HTTP_EVENT_CLICK,
    HEADER_AUTHORIZATION,
    HEADER_CONTENT_TYPE,
    CLASS_HIDDEN,
    HTTP_METHOD_POST,
    HTTP_METHOD_PUT,
    HTTP_METHOD_DELETE,
    getAuthBearerString,
    getCompanyApiPath,
} from "../../core/common.js";
import { Role, roleToString, type AuthManager } from "../../core/auth.js";
import { CacheSync, CACHE_DOMAIN_USERS } from "../../core/cache_sync.js";
import { getCapabilities } from "../../core/capabilities.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../core/read_only.js";
import { companies, siteadmin } from "../../proto/compiled_proto.js";

interface CompanyUserItem {
    id: string;
    email: string;
    name: string;
    role: string;
    role_value: number;
}

interface CompanyInvitationView {
    id: string;
    email: string;
    role: number;
    expires_at_unix_ms: number;
    invite_url: string;
}

export class CompanySettingsPage extends PanelHandler {
    private companyNameInputId = 'company-name-input';
    private companyLegalIdInputId = 'legal-id-input';
    private companyVatIdInputId = 'vat-number-input';
    private companyTypeSelectId = 'company-type-select';
    private companyPaidUntilContainerId = 'paid-until-container';
    private companyPaidUntilInputId = 'paid-until-input';
    private saveBtnId = 'save-company-button';
    private deleteBtnId = 'delete-company-button';
    private addUserBtnId = 'add-user-button';
    private newUserEmailInputId = 'new-user-email-input';
    private newUserRoleInputId = 'new-user-role-input';
    private usersSectionId = 'company-users-section';
    private usersTbodyId = 'company-users-tbody';
    private usersAddRowId = 'company-users-add-row';
    private usersStatusId = 'company-users-status';
    private inviteBannerId = 'invite-result-banner';
    private inviteBannerTextId = 'invite-result-text';
    private inviteLinkOutputId = 'invite-link-output';
    private inviteCopyBtnId = 'invite-copy-link-btn';
    private inviteMailtoLinkId = 'invite-mailto-link';
    private statusId = 'company-settings-status';
    private companyManager: CompanyManager;
    private authManager: AuthManager;

        constructor(companyManager: CompanyManager, authManager: AuthManager) {
            super('company-settings-panel');
            this.companyManager = companyManager;
            this.authManager = authManager;
        }

    async init(): Promise < void> {
            await super.init();
            const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement | null;
            const deleteBtn = document.getElementById(this.deleteBtnId) as HTMLButtonElement | null;
            const addUserBtn = document.getElementById(this.addUserBtnId) as HTMLButtonElement | null;
            const copyBtn = document.getElementById(this.inviteCopyBtnId) as HTMLButtonElement | null;

            deleteBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.deleteCompanyClicked());
        saveBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.saveCompanyClicked());
        addUserBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.addUserClicked());
        copyBtn?.addEventListener(HTTP_EVENT_CLICK, () => this.copyInviteLinkClicked());
    }

    private isReadOnly(companyId?: string | null): boolean {
        const cid = companyId !== undefined ? companyId : (this.companyManager.getCompanyId?.() ?? undefined);
        return isReadOnlyMode(cid);
    }

    private applyReadOnlyState(companyId?: string | null): void {
        const panel = document.getElementById(this.id);
        if (panel) {
            applyReadOnlyControlState(panel, this.isReadOnly(companyId));
        }
    }

    async deleteCompanyClicked(): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId || this.isReadOnly(companyId)) return;

        const companyDetails = this.companyManager.getCompanyDetails();
        const companyName = companyDetails?.name || "";

        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;
        const deleteBtn = document.getElementById(this.deleteBtnId) as HTMLButtonElement | null;
        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        const phrase = I18n.t('DELETE_COMPANY_PHRASE');
        const inputLabel = I18n.t('DELETE_COMPANY_INPUT_LABEL').replace('{phrase}', phrase);
        const confirmed = await showConfirmationDialog({
            title: I18n.t('DELETE_COMPANY_CONFIRM_TITLE'),
            message: I18n.t('DELETE_COMPANY_CONFIRM_MESSAGE').replace('{name}', companyName),
            confirmText: I18n.t('DELETE_COMPANY_CONFIRM_BUTTON'),
            cancelText: I18n.t('DELETE_COMPANY_CANCEL_BUTTON'),
            requiredPhrase: phrase,
            requiredPhraseLabel: inputLabel
        });

        if (!confirmed) return;

        try {
            await runWithBusy(async () => {
                await this.companyManager.deleteCompany(companyId);
            }, {
                button: deleteBtn,
                message: I18n.t('DELETING_COMPANY') || 'Tar bort företag...',
            });
        } catch (error: any) {
            console.error("Error deleting company:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    async saveCompanyClicked(): Promise<void> {
        if (this.isReadOnly()) return;
        const companyNameHtmlElement = document.getElementById(this.companyNameInputId) as HTMLInputElement;
        const companyLegalIdHtmlElement = document.getElementById(this.companyLegalIdInputId) as HTMLInputElement;
        const companyVatIdHtmlElement = document.getElementById(this.companyVatIdInputId) as HTMLInputElement;
        const companyTypeSelect = document.getElementById(this.companyTypeSelectId) as HTMLSelectElement | null;
        const saveBtn = document.getElementById(this.saveBtnId) as HTMLButtonElement | null;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        const companyName = companyNameHtmlElement.value;
        const companyLegalId = companyLegalIdHtmlElement.value;
        const companyVatId = companyVatIdHtmlElement.value;
        const parsedCompanyType = companyTypeSelect ? Number.parseInt(companyTypeSelect.value, 10) : NaN;
        const companyType = !isNaN(parsedCompanyType)
            ? (parsedCompanyType as companies.CompanyProtoRow.CompanyType)
            : undefined;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }

        try {
            await runWithBusy(async () => {
                await this.companyManager.updateCompany(
                    companyName,
                    companyLegalId,
                    companyVatId,
                    companyType
                );

                if (statusEl) {
                    statusEl.textContent = I18n.t('SAVE_SUCCESS');
                    statusEl.className = 'settings-status status-success';
                }
            }, {
                button: saveBtn,
                busyText: I18n.t('SAVING', undefined, 'Sparar...'),
            });
        } catch (error: any) {
            console.error("Error updating company:", error);
            if (statusEl) {
                statusEl.textContent = error.message || I18n.t('ERROR_SAVE_FAILED');
                statusEl.className = 'settings-status status-error';
            }
        }
    }

    private setUsersStatus(msg: string, isError: boolean = false): void {
        const el = document.getElementById(this.usersStatusId);
        if (!el) return;
        el.textContent = msg;
        el.className = msg
            ? `settings-status ${isError ? 'status-error' : 'status-success'}`
            : 'settings-status';
    }

    private copyWithFeedback(btn: HTMLButtonElement, text: string): void {
        if (!text) return;
        navigator.clipboard?.writeText(text).then(() => {
            const orig = btn.textContent;
            btn.textContent = I18n.t('INVITE_COPIED');
            setTimeout(() => {
                btn.textContent = orig;
            }, 1500);
        }).catch(() => { });
    }

    private copyInviteLinkClicked(): void {
        const input = document.getElementById(this.inviteLinkOutputId) as HTMLInputElement | null;
        const btn = document.getElementById(this.inviteCopyBtnId) as HTMLButtonElement | null;
        if (input && btn && input.value) {
            this.copyWithFeedback(btn, input.value);
        }
    }

    private showInviteBanner(email: string, inviteUrl: string, role: Role): void {
        const banner = document.getElementById(this.inviteBannerId);
        const textEl = document.getElementById(this.inviteBannerTextId);
        const linkInput = document.getElementById(this.inviteLinkOutputId) as HTMLInputElement | null;
        const mailtoLink = document.getElementById(this.inviteMailtoLinkId) as HTMLAnchorElement | null;
        if (!banner || !textEl || !linkInput) return;

        const companyName = this.companyManager.getCompanyDetails()?.name || 'Kvittoburken';
        const roleName = roleToString(role);
        textEl.textContent = I18n.t('INVITE_CREATED_NOTICE', { email });
        linkInput.value = inviteUrl;

        if (mailtoLink) {
            const subject = I18n.t('INVITE_EMAIL_SUBJECT', { company: companyName });
            const body = I18n.t('INVITE_EMAIL_BODY', {
                company: companyName,
                role: roleName,
                url: inviteUrl,
            });
            mailtoLink.href = `mailto:${encodeURIComponent(email)}?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(body)}`;
        }

        banner.classList.remove(CLASS_HIDDEN);
    }

    async addUserClicked(): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId || this.isReadOnly(companyId)) return;

        const emailInput = document.getElementById(this.newUserEmailInputId) as HTMLInputElement | null;
        const roleSelect = document.getElementById(this.newUserRoleInputId) as HTMLSelectElement | null;
        const addBtn = document.getElementById(this.addUserBtnId) as HTMLButtonElement | null;
        if (!emailInput || !roleSelect) return;

        const email = emailInput.value.trim();
        if (!email) {
            this.setUsersStatus(I18n.t('INVITE_EMAIL_REQUIRED'), true);
            return;
        }
        const role = Number.parseInt(roleSelect.value, 10) as Role;

        this.setUsersStatus('');
        if (addBtn) addBtn.disabled = true;

        try {
            const token = await this.companyManager.getToken();
            const headers: Record<string, string> = {
                [HEADER_CONTENT_TYPE]: 'application/json',
            };
            if (token) {
                headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
            }

            const resp = await fetch(getCompanyApiPath(companyId, 'invitations'), {
                method: HTTP_METHOD_POST,
                headers,
                body: JSON.stringify({ email, role }),
            });

            if (!resp.ok) {
                const err = await resp.json().catch(() => ({}));
                throw new Error(err.error || I18n.t('ERROR_SAVE_FAILED'));
            }

            const view: CompanyInvitationView = await resp.json();
            emailInput.value = '';
            this.showInviteBanner(email, view.invite_url, role);
            await this.loadAndRenderUsers(companyId);
        } catch (error: any) {
            this.setUsersStatus(error?.message || I18n.t('ERROR_SAVE_FAILED'), true);
        } finally {
            if (addBtn) addBtn.disabled = false;
        }
    }

    private async loadAndRenderUsers(companyId: string): Promise<void> {
        const tbody = document.getElementById(this.usersTbodyId);
        const addRow = document.getElementById(this.usersAddRowId);
        if (!tbody) return;

        const token = await this.companyManager.getToken();
        const headers: Record<string, string> = {};
        if (token) {
            headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
        }

        const currentUser = await this.authManager.getUser();
        const myRole = this.authManager.getRole(companyId);
        const isAdmin = myRole === Role.ADMIN;

        if (addRow) {
            addRow.classList.toggle(CLASS_HIDDEN, !isAdmin);
        }

        let usersList: CompanyUserItem[] = [];
        try {
            const resp = await fetch(getCompanyApiPath(companyId, 'users'), { headers });
            if (resp.ok) {
                usersList = await resp.json();
            }
        } catch (err) {
            console.error('Failed to load company users:', err);
        }

        let invitationsList: CompanyInvitationView[] = [];
        if (isAdmin) {
            try {
                const invResp = await fetch(getCompanyApiPath(companyId, 'invitations'), { headers });
                if (invResp.ok) {
                    invitationsList = await invResp.json();
                }
            } catch (err) {
                console.error('Failed to load company invitations:', err);
            }
        }

        tbody.innerHTML = '';
        const adminCount = usersList.filter(u => u.role_value === Role.ADMIN).length;

        for (const u of usersList) {
            const tr = document.createElement('tr');
            const isSelf = currentUser?.id === u.id;
            const isOnlyAdmin = u.role_value === Role.ADMIN && adminCount <= 1;

            const namePart = u.name && u.name !== u.email
                ? `<div class="company-user-name">${escapeHtml(u.name)}</div>`
                : '';
            const selfBadge = isSelf
                ? ` <span class="badge-self">${escapeHtml(I18n.t('YOU_BADGE'))}</span>`
                : '';

            const tdEmail = document.createElement('td');
            tdEmail.innerHTML = `<div>${escapeHtml(u.email)}${selfBadge}</div>${namePart}`;
            tr.appendChild(tdEmail);

            const tdRole = document.createElement('td');
            if (isAdmin && !isOnlyAdmin) {
                const select = document.createElement('select');
                select.className = 'company-user-role-select';
                select.dataset.writeAction = 'true';
                for (const r of [Role.ADMIN, Role.CONTRIBUTOR, Role.READER, Role.EMPLOYEE]) {
                    const opt = document.createElement('option');
                    opt.value = String(r);
                    opt.textContent = roleToString(r);
                    opt.selected = r === u.role_value;
                    select.appendChild(opt);
                }
                select.addEventListener('change', async () => {
                    if (this.isReadOnly(companyId)) return;
                    const newRole = Number.parseInt(select.value, 10);
                    select.disabled = true;
                    try {
                        const rResp = await fetch(getCompanyApiPath(companyId, `users/${encodeURIComponent(u.id)}`), {
                            method: HTTP_METHOD_PUT,
                            headers: { ...headers, [HEADER_CONTENT_TYPE]: 'application/json' },
                            body: JSON.stringify({ role: newRole }),
                        });
                        if (!rResp.ok) {
                            const err = await rResp.json().catch(() => ({}));
                            throw new Error(err.error || I18n.t('ERROR_SAVE_FAILED'));
                        }
                        CacheSync.broadcastInvalidation(CACHE_DOMAIN_USERS);
                        await this.loadAndRenderUsers(companyId);
                    } catch (err: any) {
                        this.setUsersStatus(err?.message || I18n.t('ERROR_SAVE_FAILED'), true);
                        await this.loadAndRenderUsers(companyId);
                    }
                });
                tdRole.appendChild(select);
            } else {
                tdRole.textContent = roleToString(u.role_value as Role);
            }
            tr.appendChild(tdRole);

            const tdActions = document.createElement('td');
            if (isAdmin && !isOnlyAdmin) {
                const removeBtn = document.createElement('button');
                removeBtn.type = 'button';
                removeBtn.className = 'btn btn-secondary btn-sm';
                removeBtn.dataset.writeAction = 'true';
                removeBtn.textContent = I18n.t('REMOVE_USER');
                removeBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
                    if (this.isReadOnly(companyId)) return;
                    const confirmed = await showConfirmationDialog({
                        title: I18n.t('REMOVE_USER'),
                        message: I18n.t('REMOVE_USER_CONFIRM', { email: u.email }),
                        confirmText: I18n.t('REMOVE_USER'),
                        cancelText: I18n.t('CANCEL'),
                    });
                    if (!confirmed) return;

                    removeBtn.disabled = true;
                    try {
                        const delResp = await fetch(getCompanyApiPath(companyId, `users/${encodeURIComponent(u.id)}`), {
                            method: HTTP_METHOD_DELETE,
                            headers,
                        });
                        if (!delResp.ok) {
                            const err = await delResp.json().catch(() => ({}));
                            throw new Error(err.error || I18n.t('ERROR_SAVE_FAILED'));
                        }
                        CacheSync.broadcastInvalidation(CACHE_DOMAIN_USERS);
                        await this.loadAndRenderUsers(companyId);
                    } catch (err: any) {
                        this.setUsersStatus(err?.message || I18n.t('ERROR_SAVE_FAILED'), true);
                        removeBtn.disabled = false;
                    }
                });
                tdActions.appendChild(removeBtn);
            }
            tr.appendChild(tdActions);

            tbody.appendChild(tr);
        }

        for (const inv of invitationsList) {
            const tr = document.createElement('tr');
            tr.className = 'company-invitation-row';
            const expires = new Date(inv.expires_at_unix_ms).toLocaleDateString();

            const tdEmail = document.createElement('td');
            tdEmail.innerHTML = `
                <div>${escapeHtml(inv.email)} <span class="badge-pending">${escapeHtml(I18n.t('INVITE_PENDING_BADGE'))}</span></div>
                <div class="company-user-name">${escapeHtml(I18n.t('INVITE_EXPIRES', { date: expires }))}</div>
            `;
            tr.appendChild(tdEmail);

            const tdRole = document.createElement('td');
            tdRole.textContent = roleToString(inv.role as Role);
            tr.appendChild(tdRole);

            const tdActions = document.createElement('td');
            tdActions.className = 'company-invite-actions';

            const copyBtn = document.createElement('button');
            copyBtn.type = 'button';
            copyBtn.className = 'btn btn-secondary btn-sm';
            copyBtn.textContent = I18n.t('INVITE_COPY_LINK');
            copyBtn.addEventListener(HTTP_EVENT_CLICK, () => this.copyWithFeedback(copyBtn, inv.invite_url));
            tdActions.appendChild(copyBtn);

            const revokeBtn = document.createElement('button');
            revokeBtn.type = 'button';
            revokeBtn.className = 'btn btn-secondary btn-sm';
            revokeBtn.dataset.writeAction = 'true';
            revokeBtn.textContent = I18n.t('INVITE_REVOKE');
            revokeBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
                if (this.isReadOnly(companyId)) return;
                revokeBtn.disabled = true;
                try {
                    const delResp = await fetch(getCompanyApiPath(companyId, `invitations/${encodeURIComponent(inv.id)}`), {
                        method: HTTP_METHOD_DELETE,
                        headers,
                    });
                    if (!delResp.ok && delResp.status !== 404) {
                        throw new Error(I18n.t('ERROR_SAVE_FAILED'));
                    }
                    await this.loadAndRenderUsers(companyId);
                } catch (err: any) {
                    this.setUsersStatus(err?.message || I18n.t('ERROR_SAVE_FAILED'), true);
                    revokeBtn.disabled = false;
                }
            });
            tdActions.appendChild(revokeBtn);

            tr.appendChild(tdActions);
            tbody.appendChild(tr);
        }
        this.applyReadOnlyState(companyId);
    }

    async refresh(): Promise<void> {
        const companyNameHtmlElement = document.getElementById(this.companyNameInputId) as HTMLInputElement;
        const companyLegalIdHtmlElement = document.getElementById(this.companyLegalIdInputId) as HTMLInputElement;
        const companyVatIdHtmlElement = document.getElementById(this.companyVatIdInputId) as HTMLInputElement;
        const companyTypeSelect = document.getElementById(this.companyTypeSelectId) as HTMLSelectElement | null;
        const statusEl = document.getElementById(this.statusId) as HTMLParagraphElement;

        if (statusEl) {
            statusEl.textContent = '';
            statusEl.className = 'settings-status';
        }
        this.setUsersStatus('');
        document.getElementById(this.inviteBannerId)?.classList.add(CLASS_HIDDEN);

        const companyId = this.companyManager.getCompanyId();
        const companyDetails = this.companyManager.getCompanyDetails();
        if (companyDetails) {
            companyNameHtmlElement.value = companyDetails.name || '';
            companyLegalIdHtmlElement.value = companyDetails.legalId || '';
            companyVatIdHtmlElement.value = companyDetails.vatId || '';
            if (companyTypeSelect) {
                companyTypeSelect.value = String(
                    companyDetails.companyType ?? companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE
                );
            }
        } else {
            companyNameHtmlElement.value = 'No company selected';
            companyLegalIdHtmlElement.value = '';
            companyVatIdHtmlElement.value = '';
            if (companyTypeSelect) {
                companyTypeSelect.value = String(companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE);
            }
        }

        const companyPaidUntilContainer = document.getElementById(this.companyPaidUntilContainerId) as HTMLElement | null;
        const companyPaidUntilHtmlElement = document.getElementById(this.companyPaidUntilInputId) as HTMLInputElement | null;

        if (companyPaidUntilContainer) {
            companyPaidUntilContainer.classList.add(CLASS_HIDDEN);
        }
        if (companyPaidUntilHtmlElement) {
            companyPaidUntilHtmlElement.value = '';
        }

        const usersSection = document.getElementById(this.usersSectionId);
        const multiUser = getCapabilities().multi_user;
        if (usersSection) {
            usersSection.classList.toggle(CLASS_HIDDEN, !multiUser);
        }

        if (companyId) {
            if (multiUser) {
                await this.loadAndRenderUsers(companyId);
            }

            try {
                const token = await this.companyManager.getToken();
                const headers: Record<string, string> = {};
                if (token) {
                    headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
                }
                const response = await fetch(getCompanyApiPath(companyId, 'billing'), { headers });
                if (response.ok) {
                    const buffer = await response.arrayBuffer();
                    const data = siteadmin.CompanyAdminSettingsProto.decode(new Uint8Array(buffer));
                    if (data && data.paidUntilDateid && data.paidUntilDateid > 0) {
                        if (companyPaidUntilHtmlElement) {
                            companyPaidUntilHtmlElement.value = dateStringFromDateNumber(data.paidUntilDateid);
                        }
                        companyPaidUntilContainer?.classList.remove(CLASS_HIDDEN);
                    }
                }
            } catch {
                // If billing endpoint fails or is omitted in deployment, leave container hidden
            }
        }
        this.applyReadOnlyState(companyId);
    }
}
