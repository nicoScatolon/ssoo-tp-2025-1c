package globals

import (
	"context"
	"sync"
)

type Config struct {
	IPKernel   string `json:"ip_kernel"`
	PortKernel int    `json:"port_kernel"`
	PortIO     int    `json:"port_io"`
	IPIO       string `json:"ip_io"`
	LogLevel   string `json:"log_level"`
}

var ClientConfig *Config

var CtxGlobal context.Context

type HandshakeInicial struct {
	Nombre string `json:"nombre"`
	IP     string `json:"ip"`
	Puerto int    `json:"puerto"`
}

type SolicitudIO struct {
	PID    int `json:"pid"`
	Tiempo int `json:"tiempo"`
}

type RespuestaIO struct {
	PID      int    `json:"pid"`
	Nombre   string `json:"nombre"`
	Puerto   int    `json:"puerto"`
	Finalizo bool   `json:"finalizo"`
}

var MutexSolicitud = &sync.Mutex{}
var HaySolicitudActiva = false
var SolicitudGuardada SolicitudIO

var NombreIO string
