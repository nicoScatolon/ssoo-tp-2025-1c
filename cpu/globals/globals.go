package globals

import "time"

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
}

// ContextoEjecucion representa el estado actual de un proceso en ejecución
type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

type Instruccion struct {
	Tipo        string `json:"tipo"`
	Direccion   int    `json:"direccion,omitempty"`
	Tamaño      int    `json:"tamaño,omitempty"`
	Valor       string `json:"valor,omitempty"`
	Dispositivo string `json:"dispositivo,omitempty"`
	TiempoIO    int    `json:"tiempo_io,omitempty"`
}

// EstadoProceso representa el estado actual de un proceso
type EstadoProceso struct {
	PID       int       `json:"pid"`
	Estado    string    `json:"estado"`
	Timestamp time.Time `json:"timestamp"`
}
