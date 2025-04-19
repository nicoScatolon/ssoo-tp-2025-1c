package globals

import "time"

// Config contiene la configuración del módulo CPU
type Config struct {
	IPMemoria     string `json:"ip_memoria"`
	PuertoMemoria int    `json:"puerto_memoria"`
	IPKernel      string `json:"ip_kernel"`
	PuertoKernel  int    `json:"puerto_kernel"`
	PuertoCPU     int    `json:"puerto_cpu"`
	LogLevel      string `json:"log_level"`
}

// ContextoEjecucion representa el estado actual de un proceso en ejecución
type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

// Instruccion representa una instrucción recibida desde la memoria
type Instruccion struct {
	Tipo      string `json:"tipo"`
	Direccion int    `json:"direccion,omitempty"`
	Tamaño    int    `json:"tamaño,omitempty"`
	Valor     string `json:"valor,omitempty"`
	TiempoIO  int    `json:"tiempo_io,omitempty"`
}

// EstadoProceso representa el estado actual de un proceso
type EstadoProceso struct {
	PID       int       `json:"pid"`
	Estado    string    `json:"estado"`
	Timestamp time.Time `json:"timestamp"`
}
