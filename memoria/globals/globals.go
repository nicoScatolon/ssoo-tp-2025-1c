package globals

import (
	"sync"
	"time"
)

type Config struct {
	PortMemory     int    `json:"port_memory"`
	IPMemory       string `json:"ip_memory"`
	MemorySize     int    `json:"memory_size"`
	PageSize       int    `json:"page_size"`
	EntriesPerPage int    `json:"entries_per_page"`
	NumberOfLevels int    `json:"number_of_levels"`
	MemoryDelay    int    `json:"memory_delay"`
	SwapfilePath   string `json:"swapfile_path"`
	SwapDelay      int    `json:"swap_delay"`
	LogLevel       string `json:"log_level"`
	DumpPath       string `json:"dump_path"`
	ScriptPath     string `json:"script_path"`
}

var ClientConfig *Config

//============ Estructuras ===========================

// del Handshake con Kernel
type InfoInstruccionesProceso struct {
	Pcb     PCB    `json:"pcb"`
	Tamanio int    `json:"tamanio"`
	Path    string `json:"path"`
}

// del Handshake con CPU
type InfoProceso struct {
	Pcb              PCB     `json:"pcb"`
	Tamanio          int     `json:"tamanio"` //en Bytes
	IndicesPorPagina [][]int `json:"indicesPorPagina"`
}

type PCB struct {
	Pid                 int                `json:"pid"`
	Pc                  int                `json:"pcb"`
	Mtiempo             [TOTAL_ESTADOS]int `json:"mt"`
	Mestado             [TOTAL_ESTADOS]int `json:"me"`
	TiempoEstado        int64
	TiempoEntradaEstado time.Time
	Motivo              string
	Estimacion          float64
}
type PIDRequest struct {
	PID int `json:"pid"`
}
type EntradaTabla struct {
	Presente bool
	Marco    int         // Si esta presente, a que marco apunta
	Subtabla *TablaNivel // nil si es el ultimo nivel
}

type TablaNivel map[int]*EntradaTabla

type TablaPorProceso struct { //una por PID
	TablaRaiz       TablaNivel
	MarcosAsignados map[int]bool //marcos asignados al proceso
}

type InfoMemoria struct {
	PageSize          int `json:"page_size"`
	EntradasPorPagina int `json:"entradas_por_pagina"`
	NumeroDeNiveles   int `json:"numero_de_niveles"`
}

type InfoProcesoSWAP struct {
	Pid    int
	Base   int64
	Limite int64
	Orden  []OrdenDeSwap
}
type OrdenDeSwap struct {
	Indices []int
	Marco   int
}

type Metricas struct {
	AccesosTP      int // Cantidad de accesos a Tablas de Paginas
	Instrucciones  int // Cantidad de instrucciones solicitadas
	BajadasSwap    int // Cantidad de bajadas a SWAP (descargas)
	SubidasMemoria int // Cantidad de subidas a memoria principal
	Lecturas       int // Cantidad de lecturas de memoria
	Escrituras     int // Cantidad de escrituras de memoria
}

//====================================================

const TOTAL_ESTADOS = 8 //se harcodea el valor (viene asi desde kernel)

// Memoria de usuario
var MemoriaFisica []byte //Un slice (vector) de la memoria fisica

// Tablas de paginas
var TablasDeMemoria = make(map[int]*TablaPorProceso) //Tabla de PID a Tabla Raiz del proceso

// Instrucciones por proceso (pid), archivo de pseudocodigo
var InstruccionesPorProceso = make(map[int][]string)

var TotalFrames int     // Total de marcos de memoria fisica
var BitmapMarcos []bool // false = libre

// Mutexes para evitar race conditions
var MutexMemoriaFisica sync.Mutex
var MutexTablasDeMemoria sync.RWMutex
var MutexInstruccionesPorProceso sync.RWMutex
var MutexMetricasPorProceso sync.RWMutex
var MutexArchivoSwap sync.Mutex
var MutexProcesosEnSwap sync.RWMutex
var MutexArchivoInstrucciones sync.Mutex

// Metricas por proceso (PID, metricas)
var MetricasPorProceso = make(map[int]*Metricas)

// Procesos en SWAP
var ProcesosEnSwap = make(map[int]*InfoProcesoSWAP) // PID -> Proceso
