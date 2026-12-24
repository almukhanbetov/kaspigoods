package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/productimport"
)

const productsUsage = `usage:
  importer products import --source didar --seller CODE [--create-source --source-name NAME]
                           [--create-seller --seller-name NAME] [--sheet S] [--header-row N]
                           [--on-existing update|skip] [--on-duplicate review|skip] [--archived archive|skip|draft]
                           [--overwrite-edited] [--no-match] [--report FILE.csv] [--apply] FILE.xlsx
      without --apply only a dry run is executed
  importer products template FILE.xlsx     demo template (fictional products)`

func productsCmd(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		fmt.Println(productsUsage)
		return errors.New("products: command required")
	}
	switch args[0] {
	case "template":
		if len(args) != 2 {
			return errors.New("products template: output file required")
		}
		f, err := productimport.Template()
		if err != nil {
			return err
		}
		defer f.Close()
		return f.SaveAs(args[1])
	case "import":
		o := productimport.Options{Actor: "cli", Lang: "ru"}
		fs := flag.NewFlagSet("products import", flag.ContinueOnError)
		fs.StringVar(&o.Source, "source", "", "data source code")
		fs.BoolVar(&o.CreateSource, "create-source", false, "create the source if it does not exist")
		fs.StringVar(&o.SourceName, "source-name", "", "name of a new source")
		fs.StringVar(&o.Seller, "seller", "", "seller code")
		fs.BoolVar(&o.CreateSeller, "create-seller", false, "create the seller if it does not exist")
		fs.StringVar(&o.SellerName, "seller-name", "", "name of a new seller")
		fs.StringVar(&o.Sheet, "sheet", "", "worksheet (default: first)")
		fs.IntVar(&o.HeaderRow, "header-row", 0, "header row (default: detect)")
		fs.StringVar(&o.OnExisting, "on-existing", "", "update|skip")
		fs.StringVar(&o.OnDuplicate, "on-duplicate", "", "review|skip")
		fs.StringVar(&o.Archived, "archived", "", "archive|skip|draft")
		fs.BoolVar(&o.OverwriteEdited, "overwrite-edited", false, "overwrite values changed by editors")
		noMatch := fs.Bool("no-match", false, "do not propose category mappings")
		report := fs.String("report", "", "write issues to a CSV file")
		apply := fs.Bool("apply", false, "write to the database")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			fmt.Println(productsUsage)
			return errors.New("products import: one XLSX file required")
		}
		o.Match, o.DryRun, o.FileName = !*noMatch, !*apply, filepath.Base(fs.Arg(0))
		st, err := os.Stat(fs.Arg(0))
		if err != nil {
			return err
		}
		if st.Size() > productimport.DefaultLimits.FileBytes {
			return fmt.Errorf("the file is larger than %d MiB", productimport.DefaultLimits.FileBytes>>20)
		}
		data, err := os.ReadFile(fs.Arg(0))
		if err != nil {
			return err
		}
		wb, err := productimport.Open(data, productimport.DefaultLimits)
		if err != nil {
			return err
		}
		defer wb.Close()
		s := productimport.Store{Pool: pool}
		res, runErr := s.Run(ctx, wb, o)
		if *report != "" {
			f, err := os.Create(*report)
			if err != nil {
				return errors.Join(runErr, err)
			}
			if err := errors.Join(productimport.WriteReport(f, res.Issues, "ru"), f.Close()); err != nil {
				return errors.Join(runErr, err)
			}
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))
		return runErr
	default:
		fmt.Println(productsUsage)
		return fmt.Errorf("products: unknown command %q", args[0])
	}
}
