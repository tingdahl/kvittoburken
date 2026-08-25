import { accounting } from "../../../proto/compiled_proto.js";

export interface AccountReportRow {
    accountNumber: number;
    accountName: string;
    amount: number; // in öre / cents
}

export interface AccountGroupReport {
    code: number; // e.g. 19
    rangeStr: string; // e.g. "1900–1999"
    name: string; // e.g. "Kassa och bank"
    total: number; // in öre / cents
    accounts: AccountReportRow[];
}

export interface AccountClassReport {
    code: number; // e.g. 1
    rangeStr: string; // e.g. "1000–1999"
    name: string; // e.g. "Tillgångar"
    total: number; // in öre / cents
    groups: AccountGroupReport[];
}

export interface BalanceSheetReport {
    asOfDateId: number;
    assets: AccountClassReport[];
    totalAssets: number;
    equityAndLiabilities: AccountClassReport[];
    totalEquityAndLiabilities: number;
    calculatedPeriodResult: number;
}

export interface PnLReport {
    startDateId: number;
    endDateId: number;
    revenues: AccountClassReport[];
    totalRevenues: number;
    operatingCosts: AccountClassReport[];
    totalOperatingCosts: number;
    operatingResult: number; // totalRevenues - totalOperatingCosts
    financialItems: AccountClassReport[];
    totalFinancialItems: number; // financial income - financial expenses
    resultAfterFinancialItems: number; // operatingResult + totalFinancialItems
    netResult: number; // totalRevenues - (totalOperatingCosts - totalFinancialItems)
}

export interface AccountMovement {
    debit: number;
    credit: number;
    net: number; // debit - credit
}

// Standard BAS 2-digit account group definitions in Swedish
const BAS_GROUP_NAMES: Record<number, string> = {
    // Class 1 - Tillgångar
    10: "Immateriella anläggningstillgångar",
    11: "Byggnader och mark",
    12: "Maskiner och inventarier",
    13: "Finansiella anläggningstillgångar",
    14: "Varulager m.m.",
    15: "Kundfordringar",
    16: "Övriga kortfristiga fordringar",
    17: "Förutbetalda kostnader och upplupna intäkter",
    18: "Kortfristiga placeringar",
    19: "Kassa och bank",

    // Class 2 - Eget kapital och skulder
    20: "Eget kapital",
    21: "Obeskattade reserver",
    22: "Avsättningar",
    23: "Långfristiga skulder",
    24: "Kortfristiga skulder till leverantörer",
    25: "Skatteskulder",
    26: "Moms och punktskatter",
    27: "Personalens skatter och avgifter",
    28: "Övriga kortfristiga skulder",
    29: "Upplupna kostnader och förutbetalda intäkter",

    // Class 3 - Rörelsens inkomster/intäkter
    30: "Huvudintäkter",
    31: "Försäljning varor",
    32: "Försäljning tjänster",
    33: "Försäljning övrigt",
    34: "Övriga intäkter",
    35: "Fakturerade kostnader",
    36: "Sidointäkter",
    37: "Intäktskorrigeringar",
    38: "Aktiverat arbete för egen räkning",
    39: "Övriga rörelseintäkter",

    // Class 4 - Kostnader för varor, material och köpta tjänster
    40: "Inköp av varor och material",
    41: "Legotillverkning",
    42: "Köpta tjänster",
    44: "Förändring av lager",
    45: "Övriga direkta kostnader",
    49: "Förändring av varulager",

    // Class 5 - Övriga externa rörelsekostnader
    50: "Lokalkostnader",
    51: "Fastighetskostnader",
    52: "Hyra av anläggningstillgångar",
    53: "Energikostnader",
    54: "Förbrukningsinventarier och förbrukningsmaterial",
    55: "Reparation och underhåll",
    56: "Transportmedelskostnader",
    57: "Frakter och transporter",
    58: "Resekostnader",
    59: "Reklam och PR",

    // Class 6 - Övriga externa rörelsekostnader (forts.)
    60: "Övriga försäljningskostnader",
    61: "Kontorsmateriel och trycksaker",
    62: "Tele och post",
    63: "Företagsförsäkringar och självrisker",
    64: "Förvaltningskostnader",
    65: "Övriga externa tjänster",
    68: "Inhyrd personal",
    69: "Övriga externa kostnader",

    // Class 7 - Personalkostnader och avskrivningar
    70: "Löner till företagsledare",
    72: "Löner till anställda",
    73: "Kostnadsersättningar och förmåner",
    74: "Pensionskostnader",
    75: "Sociala och andra avgifter",
    76: "Övriga personalkostnader",
    77: "Nedskrivningar",
    78: "Avskrivningar av anläggningstillgångar",
    79: "Övriga rörelsekostnader",

    // Class 8 - Finansiella och andra poster
    80: "Resultat från andelar i koncernföretag",
    81: "Resultat från andelar i intresseföretag",
    82: "Resultat från övriga värdepapper",
    83: "Övriga ränteintäkter och liknande intäkter",
    84: "Räntekostnader och liknande kostnader",
    88: "Bokslutsdispositioner",
    89: "Skatter och årets resultat"
};

const BAS_CLASS_NAMES: Record<number, string> = {
    1: "Tillgångar",
    2: "Eget kapital och skulder",
    3: "Rörelsens intäkter",
    4: "Kostnader för varor, material och köpta tjänster",
    5: "Övriga externa rörelsekostnader",
    6: "Övriga externa rörelsekostnader (forts.)",
    7: "Personalkostnader och avskrivningar",
    8: "Finansiella poster och skatter"
};

export class AccountingCalculator {
    private accountsMap: Map<number, string> = new Map();
    private activeTransactions: accounting.ITransactionRowProto[] = [];
    private initialBalance: accounting.ITransactionRowProto | null = null;

    constructor(
        accounts: accounting.IAccountProto[],
        transactions: accounting.ITransactionRowProto[],
        initialBalance?: accounting.ITransactionRowProto | null
    ) {
        for (const acc of accounts) {
            if (acc.number != null) {
                this.accountsMap.set(acc.number, acc.name || `Konto ${acc.number}`);
            }
        }

        // Exclude cancelled and cancelling transactions
        const cancelledIds = new Set<number>();
        for (const tx of transactions) {
            if (tx.cancelsTransactionId && tx.cancelsTransactionId > 0) {
                cancelledIds.add(tx.cancelsTransactionId);
            }
        }

        this.activeTransactions = transactions.filter(tx => {
            const cancelsId = tx.cancelsTransactionId ?? 0;
            const isCancelling = cancelsId > 0;
            const isCancelled = tx.transactionId != null && cancelledIds.has(tx.transactionId);
            return !isCancelling && !isCancelled;
        });

        this.initialBalance = initialBalance || null;
    }

    public getAccountName(accountNumber: number): string {
        return this.accountsMap.get(accountNumber) || `Konto ${accountNumber}`;
    }

    public getGroupName(groupCode: number): string {
        return BAS_GROUP_NAMES[groupCode] || `Kontogrupp ${groupCode}`;
    }

    public getClassName(classCode: number): string {
        return BAS_CLASS_NAMES[classCode] || `Kontoklass ${classCode}`;
    }

    /**
     * Calculates the balance of an account as of a given date (including initial balance).
     * For Class 1 (Assets): Positive = Debit balance (normal asset).
     * For Class 2 (Liabilities/Equity): Positive = Credit balance (normal liability/equity).
     * For Classes 3-8: Raw net movement (debit - credit).
     */
    public getAccountBalance(accountNumber: number, asOfDateId: number): number {
        let netDebitMinusCredit = 0;

        // 1. Add Initial Balance (only applies to balance sheet accounts: classes 1 & 2)
        const accountClass = Math.floor(accountNumber / 1000);
        if (this.initialBalance && (accountClass === 1 || accountClass === 2)) {
            const initCols = this.initialBalance.columns || {};
            const rawVal = initCols[accountNumber];
            if (rawVal != null) {
                const valNum = typeof rawVal === 'number' ? rawVal : (rawVal as any).toNumber();
                netDebitMinusCredit += valNum;
            }
        }

        // 2. Add cumulative active transactions up to asOfDateId
        for (const tx of this.activeTransactions) {
            const dateId = tx.dateId ?? 0;
            if (dateId > asOfDateId) continue;

            const cols = tx.columns || {};
            const rawVal = cols[accountNumber];
            if (rawVal != null) {
                const valNum = typeof rawVal === 'number' ? rawVal : (rawVal as any).toNumber();
                netDebitMinusCredit += valNum;
            }
        }

        // Return accounting convention sign
        if (accountClass === 1) {
            return netDebitMinusCredit; // Debit is positive for assets
        } else if (accountClass === 2) {
            return -netDebitMinusCredit; // Credit is positive for liabilities/equity
        } else {
            return netDebitMinusCredit;
        }
    }

    /**
     * Calculates the movement for an account during a period [startDateId, endDateId].
     */
    public getAccountMovement(accountNumber: number, startDateId: number, endDateId: number): AccountMovement {
        let debit = 0;
        let credit = 0;

        for (const tx of this.activeTransactions) {
            const dateId = tx.dateId ?? 0;
            if (dateId < startDateId || dateId > endDateId) continue;

            const cols = tx.columns || {};
            const rawVal = cols[accountNumber];
            if (rawVal != null) {
                const valNum = typeof rawVal === 'number' ? rawVal : (rawVal as any).toNumber();
                if (valNum > 0) {
                    debit += valNum;
                } else if (valNum < 0) {
                    credit += -valNum;
                }
            }
        }

        return {
            debit,
            credit,
            net: debit - credit
        };
    }

    /**
     * Calculates the Balance Sheet as of `asOfDateId`.
     * Balances are summarized per class and group, filtering out items with 0 balance.
     */
    public calculateBalanceSheet(asOfDateId: number): BalanceSheetReport {
        const year = Math.floor(asOfDateId / 10000);
        const yearStartDateId = year * 10000 + 101; // YYYY-01-01

        // Collect all distinct account numbers in transactions & initial balances
        const accountsWithData = new Set<number>();
        if (this.initialBalance?.columns) {
            for (const accStr of Object.keys(this.initialBalance.columns)) {
                accountsWithData.add(Number.parseInt(accStr));
            }
        }
        for (const tx of this.activeTransactions) {
            if ((tx.dateId ?? 0) <= asOfDateId && tx.columns) {
                for (const accStr of Object.keys(tx.columns)) {
                    accountsWithData.add(Number.parseInt(accStr));
                }
            }
        }

        // Group accounts into Class 1 (Assets) and Class 2 (Liabilities/Equity)
        const assetsAccounts: AccountReportRow[] = [];
        const equityAndLiabilitiesAccounts: AccountReportRow[] = [];

        for (const accNum of accountsWithData) {
            const accClass = Math.floor(accNum / 1000);
            if (accClass === 1) {
                const balance = this.getAccountBalance(accNum, asOfDateId);
                if (balance !== 0) {
                    assetsAccounts.push({
                        accountNumber: accNum,
                        accountName: this.getAccountName(accNum),
                        amount: balance
                    });
                }
            } else if (accClass === 2) {
                const balance = this.getAccountBalance(accNum, asOfDateId);
                if (balance !== 0) {
                    equityAndLiabilitiesAccounts.push({
                        accountNumber: accNum,
                        accountName: this.getAccountName(accNum),
                        amount: balance
                    });
                }
            }
        }

        // Calculate Net Period Result from PnL (Classes 3-8) for current year up to asOfDateId
        const pnl = this.calculatePnL(yearStartDateId, asOfDateId);
        const calculatedPeriodResult = pnl.netResult;

        // Build hierarchical classes & groups
        const assetsClasses = this.buildClassReports(assetsAccounts, [1]);
        const equityAndLiabilitiesClasses = this.buildClassReports(equityAndLiabilitiesAccounts, [2]);

        // Add calculated period result to Equity (group 20 / Eget kapital) if non-zero
        if (calculatedPeriodResult !== 0) {
            let class2 = equityAndLiabilitiesClasses.find(c => c.code === 2);
            if (!class2) {
                class2 = {
                    code: 2,
                    rangeStr: "2000–2999",
                    name: this.getClassName(2),
                    total: 0,
                    groups: []
                };
                equityAndLiabilitiesClasses.push(class2);
            }

            let group20 = class2.groups.find(g => g.code === 20);
            if (!group20) {
                group20 = {
                    code: 20,
                    rangeStr: "2000–2099",
                    name: this.getGroupName(20),
                    total: 0,
                    accounts: []
                };
                class2.groups.unshift(group20);
            }

            group20.accounts.push({
                accountNumber: 2099,
                accountName: "Beräknat resultat för perioden",
                amount: calculatedPeriodResult
            });
            group20.total += calculatedPeriodResult;
            class2.total += calculatedPeriodResult;
        }

        const totalAssets = assetsClasses.reduce((sum, c) => sum + c.total, 0);
        const totalEquityAndLiabilities = equityAndLiabilitiesClasses.reduce((sum, c) => sum + c.total, 0);

        return {
            asOfDateId,
            assets: assetsClasses,
            totalAssets,
            equityAndLiabilities: equityAndLiabilitiesClasses,
            totalEquityAndLiabilities,
            calculatedPeriodResult
        };
    }

    /**
     * Calculates the PnL report for the period [startDateId, endDateId].
     */
    public calculatePnL(startDateId: number, endDateId: number): PnLReport {
        const accountsWithData = new Set<number>();
        for (const tx of this.activeTransactions) {
            const dateId = tx.dateId ?? 0;
            if (dateId >= startDateId && dateId <= endDateId && tx.columns) {
                for (const accStr of Object.keys(tx.columns)) {
                    accountsWithData.add(Number.parseInt(accStr));
                }
            }
        }

        const revenueAccounts: AccountReportRow[] = [];
        const operatingCostAccounts: AccountReportRow[] = [];
        const financialAccounts: AccountReportRow[] = [];

        for (const accNum of accountsWithData) {
            const accClass = Math.floor(accNum / 1000);
            if (accClass === 3) {
                // Revenues: Credit is positive revenue
                const movement = this.getAccountMovement(accNum, startDateId, endDateId);
                const netRevenue = movement.credit - movement.debit;
                if (netRevenue !== 0) {
                    revenueAccounts.push({
                        accountNumber: accNum,
                        accountName: this.getAccountName(accNum),
                        amount: netRevenue
                    });
                }
            } else if (accClass >= 4 && accClass <= 7) {
                // Operating Costs: Debit is positive cost
                const movement = this.getAccountMovement(accNum, startDateId, endDateId);
                const netCost = movement.debit - movement.credit;
                if (netCost !== 0) {
                    operatingCostAccounts.push({
                        accountNumber: accNum,
                        accountName: this.getAccountName(accNum),
                        amount: netCost
                    });
                }
            } else if (accClass === 8) {
                // Financial Items: 8000-8399 are financial income (Credit - Debit), 8400+ are financial costs/taxes (Debit - Credit)
                const movement = this.getAccountMovement(accNum, startDateId, endDateId);
                let netItem = 0;
                if (accNum < 8400) {
                    // Financial income
                    netItem = movement.credit - movement.debit;
                } else {
                    // Financial costs & taxes (cost is negative impact on result)
                    netItem = -(movement.debit - movement.credit);
                }

                if (netItem !== 0) {
                    financialAccounts.push({
                        accountNumber: accNum,
                        accountName: this.getAccountName(accNum),
                        amount: netItem
                    });
                }
            }
        }

        const revenues = this.buildClassReports(revenueAccounts, [3]);
        const operatingCosts = this.buildClassReports(operatingCostAccounts, [4, 5, 6, 7]);
        const financialItems = this.buildClassReports(financialAccounts, [8]);

        const totalRevenues = revenues.reduce((sum, c) => sum + c.total, 0);
        const totalOperatingCosts = operatingCosts.reduce((sum, c) => sum + c.total, 0);
        const operatingResult = totalRevenues - totalOperatingCosts;

        const totalFinancialItems = financialItems.reduce((sum, c) => sum + c.total, 0);
        const resultAfterFinancialItems = operatingResult + totalFinancialItems;
        const netResult = resultAfterFinancialItems;

        return {
            startDateId,
            endDateId,
            revenues,
            totalRevenues,
            operatingCosts,
            totalOperatingCosts,
            operatingResult,
            financialItems,
            totalFinancialItems,
            resultAfterFinancialItems,
            netResult
        };
    }

    private buildClassReports(accounts: AccountReportRow[], classCodes: number[]): AccountClassReport[] {
        const classesMap = new Map<number, Map<number, AccountReportRow[]>>();

        for (const row of accounts) {
            const classCode = Math.floor(row.accountNumber / 1000);
            const groupCode = Math.floor(row.accountNumber / 100);

            if (!classesMap.has(classCode)) {
                classesMap.set(classCode, new Map());
            }
            const groupsMap = classesMap.get(classCode)!;
            if (!groupsMap.has(groupCode)) {
                groupsMap.set(groupCode, []);
            }
            groupsMap.get(groupCode)!.push(row);
        }

        const classReports: AccountClassReport[] = [];

        for (const classCode of classCodes) {
            const groupsMap = classesMap.get(classCode);
            if (!groupsMap || groupsMap.size === 0) continue;

            const groupReports: AccountGroupReport[] = [];
            const sortedGroupCodes = Array.from(groupsMap.keys()).sort((a, b) => a - b);

            for (const groupCode of sortedGroupCodes) {
                const accs = groupsMap.get(groupCode)!;
                accs.sort((a, b) => a.accountNumber - b.accountNumber);
                const groupTotal = accs.reduce((sum, a) => sum + a.amount, 0);

                if (groupTotal !== 0 || accs.length > 0) {
                    groupReports.push({
                        code: groupCode,
                        rangeStr: `${groupCode * 100}–${groupCode * 100 + 99}`,
                        name: this.getGroupName(groupCode),
                        total: groupTotal,
                        accounts: accs
                    });
                }
            }

            const classTotal = groupReports.reduce((sum, g) => sum + g.total, 0);
            if (groupReports.length > 0) {
                classReports.push({
                    code: classCode,
                    rangeStr: `${classCode * 1000}–${classCode * 1000 + 999}`,
                    name: this.getClassName(classCode),
                    total: classTotal,
                    groups: groupReports
                });
            }
        }

        return classReports;
    }
}
