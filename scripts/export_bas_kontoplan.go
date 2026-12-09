package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"bokforing/accounting/bastemplates"
)

func resolveRepoRoot() string {
	if _, err := os.Stat("client"); err == nil {
		return "."
	}
	if _, err := os.Stat(filepath.Join("..", "client")); err == nil {
		return ".."
	}
	return "."
}

func main() {
	destPath := filepath.Join(resolveRepoRoot(), "client", "src", "features", "accounting", "bas_kontoplan.ts")

	type TSAccount struct {
		Number         int32  `json:"number"`
		Name           string `json:"name"`
		Description    string `json:"description"`
		Incorporated   bool   `json:"incorporated"`
		SoleProprietor bool   `json:"soleProprietor"`
	}

	tsAccounts := make([]TSAccount, len(bastemplates.BASKontoplan))
	for i, a := range bastemplates.BASKontoplan {
		tsAccounts[i] = TSAccount{
			Number:         a.Number,
			Name:           a.Name,
			Description:    a.Description,
			Incorporated:   a.Incorporated,
			SoleProprietor: a.SoleProprietor,
		}
	}

	bytes, err := json.MarshalIndent(tsAccounts, "    ", "    ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to marshal BASKontoplan: %v\n", err)
		os.Exit(1)
	}

	content := fmt.Sprintf(`/**
 * Standard Swedish BAS Kontoplan.
 * Sourced from server/accounting/accounttemplates.go.
 */

export interface BASAccountTemplate {
    number: number;
    name: string;
    description: string;
    incorporated: boolean;
    soleProprietor: boolean;
}

export const BAS_KONTOPLAN: BASAccountTemplate[] = %s;

export function getBASKontoplan(isIncorporated: boolean): BASAccountTemplate[] {
    return BAS_KONTOPLAN.filter(acc => isIncorporated ? acc.incorporated : acc.soleProprietor);
}
`, string(bytes))

	err = os.WriteFile(destPath, []byte(content), 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to write %s: %v\n", destPath, err)
		os.Exit(1)
	}
	fmt.Printf("Successfully generated %s (%d accounts)\n", destPath, len(bastemplates.BASKontoplan))
}
