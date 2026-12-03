package config

// CatalogWorker settings stay server-side in the API and worker.
type CatalogWorker struct {
	URL   string
	Token string
}

func (CatalogWorker) Prefix() string { return "CATALOG_WORKER" }
