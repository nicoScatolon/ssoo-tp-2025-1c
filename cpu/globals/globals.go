package globals

// Config contiene la configuración del módulo CPU
type Config struct {
	IPCpu            string `json:"ip_cpu"`
	PuertoCPU        int    `json:"puerto_cpu"`
	IPMemoria        string `json:"ip_memoria"`
	PuertoMemoria    int    `json:"puerto_memoria"`
	IPKernel         string `json:"ip_kernel"`
	PuertoKernel     int    `json:"puerto_kernel"`
	TLBEntries       int    `json:"tlb_entries"`
	TLBReplacement   string `json:"tlb_replacement"`
	CacheEntries     int    `json:"cache_entries"`
	CacheReplacement string `json:"cache_replacement"`
	CacheDelay       int    `json:"cache_delay"`
	LogLevel         string `json:"log_level"`
	PageSize         int    `json:"page_size"`
	EntriesPerPage   int    `json:"entries_per_page"`
	NumberOfLevels   int    `json:"number_of_levels"`
}

var ConfigCPU *Config

var IdCPU string
