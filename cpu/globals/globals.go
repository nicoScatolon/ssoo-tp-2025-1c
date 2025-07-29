package globals

import (
	"sync"
	"time"
)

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
	NoopDelay        int    `json:"noop_delay"` //debe ser minimo
	PageSize         int
	EntriesPerPage   int
	NumberOfLevels   int
}

var ConfigCPU *Config

// STRUCTS
type Handshake struct {
	Identificador string `json:"identificador"`
	IP            string `json:"ip"`
	Puerto        int    `json:"puerto"`
}

type InfoMemoria struct {
	PageSize          int `json:"page_size"`
	EntradasPorPagina int `json:"entradas_por_pagina"`
	NumeroDeNiveles   int `json:"numero_de_niveles"`
}

type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

var TERMINADO = false // Indica si el CPU ha terminado su ejecución
var TERMINADOMutex sync.Mutex

// PID del proceso actualmente en ejecución
var ContextoActualPID int = -1
var ContextoActualPIDMutex sync.RWMutex

var HabilitadoParaEjecutar bool = false
var HabilitadoMutex sync.Mutex

type Instruccion struct {
	Tipo        string `json:"tipo"`                     //Tipo de instrucción: NOOP, READ, WRITE, GOTO, IO, INIT_PROC, DUMP_MEMORY, EXIT
	NombreArch  string `json:"nombre_archivo,omitempty"` //Nombre del archivo De instrucciones
	Direccion   int    `json:"direccion,omitempty"`      // para READ, WRITE
	Tamanio     int    `json:"tamanio,omitempty"`        // para INIT_PROC y READ
	Valor       string `json:"valor,omitempty"`          // para GOTO
	Dispositivo string `json:"dispositivo,omitempty"`    // para IO
	TiempoIO    int    `json:"tiempo_io,omitempty"`      // para IO
}

type EntradaTLB struct {
	Marco         int
	Timestamp     time.Time //para LRU
	TiempoDeCarga time.Time // para FIFO
}

type EntradaCache struct {
	Contenido  []byte
	Modificado bool
	Uso        bool // Bit de uso para el algoritmo de reemplazo
}

type PeticionMarco struct {
	PID     int   `json:"pid"`
	Indices []int `json:"indices"`
}
type Continuar struct {
	PID          int  `json:"pid"`
	FinDeProceso bool `json:"findeproceso"`
}

type ParametrosLectura struct {
	PagInicio    int
	PagEnd       int
	OffsetInicio int
	OffsetEnd    int
}

// Vectores y maps globales
var TLB = make(map[int]*EntradaTLB) // clave: número de página
var TLBMutex sync.Mutex

var Cache = make(map[int]*EntradaCache) // clave: número de página
var CacheMutex sync.Mutex

var CanalesContinuar = make(map[int]chan Continuar) // PID → canal (con motivo)
var CanalesMutex sync.Mutex

var Interrupciones = make(map[int]chan struct{})
var InterrupcionesMutex sync.Mutex

// Estas deberían llevar mutex??
var OrdenCache []int //Esto supongo que si
var PunteroClock int // Diria que no, es unico en el sistema y solo se mueve cuando se intenta recorrer
