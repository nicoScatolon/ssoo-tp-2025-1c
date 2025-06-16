package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
	"os"
	"io"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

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

var config *globals.Config
var tlb []EntradaTLB
var cache []EntradaCache
var tlbMu sync.Mutex
var cacheMu sync.Mutex
var punteroClock int

type EntradaTLB struct {
	PID       int
	Pagina    int
	Marco     int
	Timestamp time.Time
}

type EntradaCache struct {
	PID        int
	Pagina     int
	Contenido  string
	Modificado bool
	Referencia bool
}

func IniciarConfiguracionCPU() {
	globals.ConfigCPU = &globals.Config{}
	config = globals.ConfigCPU

	err := connectionUtils.IniciarConfiguracion("./configsCPU/config.json", config)
	if err != nil {
		log.Fatalf("Error al cargar la configuración: %v", err)
	}
}

func RealizarHandshake(identificador string) {
	handshake := connectionUtils.Handshake{
		Identificador: identificador,
		IP:            config.IPCpu,
		Puerto:        config.PuertoCPU,
	}

	log.Println("Enviando handshake al Kernel...")
	if err := connectionUtils.EnviarHandshake(config.IPKernel, config.PuertoKernel, handshake); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
	}
}

func HandleDispatch(w http.ResponseWriter, r *http.Request) {
	var ctx ContextoEjecucion
	err := json.NewDecoder(r.Body).Decode(&ctx)
	if err != nil {
		http.Error(w, "Error al recibir contexto", http.StatusBadRequest)
		return
	}
	log.Printf("Recibido proceso PID: %d, PC: %d", ctx.PID, ctx.PC)

	go EjecutarProceso(ctx)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func EjecutarProceso(ctx ContextoEjecucion) {
	for {
		instr, err := ObtenerInstruccion(ctx)
		if err != nil {
			log.Println("Error al obtener instrucción:", err)
			break
		}
		EjecutarInstruccion(instr, &ctx)

		if VerificarInterrupción(ctx.PID) {
			EnviarInterrupcionAlKernel(ctx)
			return
		}
	}
}

//Fetch
func ObtenerInstruccion(ctx ContextoEjecucion) (*Instruccion, error) { 
	url := fmt.Sprintf("http://%s:%d/get-instruction", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{"pid": ctx.PID, "pc": ctx.PC})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var instr Instruccion
	json.NewDecoder(resp.Body).Decode(&instr)
	log.Printf("## PID: %d - FETCH - Program Counter: %d", ctx.PID, ctx.PC)
	log.Printf("## PID: %d - Ejecutando: %s - %v", ctx.PID, instr.Tipo, instr)
	return &instr, nil
}

// Execute
func EjecutarInstruccion(instr *Instruccion, ctx *ContextoEjecucion) { 
	switch DecodificarInstruccion(instr) {

	case "noop":
		time.Sleep(100 * time.Millisecond)
		ctx.PC++

	case "requiere_traduccion":
		dirFisica, pagina, err := TraducirDireccion(ctx.PID, instr.Direccion)
		if err != nil {
			log.Printf("Error en traducción MMU: %v", err)
			return
		}

		if instr.Tipo == "READ" {
			var contenido string
			if config.CacheEntries > 0 {
				if val, hit := BuscarEnCache(ctx.PID, pagina); hit {
					contenido = val
				} else {
					contenido = LeerMemoria(ctx.PID, dirFisica, instr.Tamaño)
					AgregarACache(ctx.PID, pagina, contenido, false)
				}
			} else {
				contenido = LeerMemoria(ctx.PID, dirFisica, instr.Tamaño)
			}

			log.Printf("PID: %d - Acción: LEER - Dirección Física: %d - Valor: %s", ctx.PID, dirFisica, contenido)
			fmt.Printf("PID %d: Resultado de READ: %s\n", ctx.PID, contenido)
			ctx.PC++

		} else if instr.Tipo == "WRITE" {
			if config.CacheEntries > 0 {
				AgregarACache(ctx.PID, pagina, instr.Valor, true)
			} else {
				EscribirEnMemoria(ctx.PID, dirFisica, instr.Valor)
			}

			log.Printf("PID: %d - Acción: ESCRIBIR - Dirección Física: %d - Valor: %s", ctx.PID, dirFisica, instr.Valor)
			ctx.PC++
		}

	case "salto":
		ctx.PC = instr.Direccion

	case "syscall":
		LimpiarTLBPorPID(ctx.PID)
		LimpiarCachePorPID(ctx.PID)
		EnviarSyscallAlKernel(*ctx, instr)

	case "invalida":
		log.Printf("Instrucción desconocida: %s", instr.Tipo)
	}
}

// Decode
func DecodificarInstruccion(instr *Instruccion) string { 
	switch instr.Tipo {
	case "NOOP":
		return "noop"
	case "READ", "WRITE":
		return "requiere_traduccion"
	case "GOTO":
		return "salto"
	case "IO", "INIT_PROC", "DUMP_MEMORY", "EXIT":
		return "syscall"
	default:
		return "invalida"
	}
}

// CheckInterrupt
func VerificarInterrupción(pid int) bool {
	select {
	case <-time.After(100 * time.Millisecond):
		return false
	}
}

func TraducirDireccion(pid int, dirLogica int) (int, int, error) {
	tamPagina := 64 //REVISAR, ESTA HARDCODEADO. Memoria tiene estos datos
	cantEntradas := 4
	niveles := 2

	nroPagina := dirLogica / tamPagina
	desplazamiento := dirLogica % tamPagina

	tlbMu.Lock()
	for i, entrada := range tlb {
		if entrada.PID == pid && entrada.Pagina == nroPagina {
			tlb[i].Timestamp = time.Now()
			tlbMu.Unlock()
			log.Printf("PID: %d - TLB HIT - Pagina: %d", pid, nroPagina)
			return entrada.Marco*tamPagina + desplazamiento, nroPagina, nil
		}
	}
	tlbMu.Unlock()
	log.Printf("PID: %d - TLB MISS - Pagina: %d", pid, nroPagina)

	// Simulación de consulta de marco
	marco, err := SolicitarMarcoAMemoria(pid, nroPagina, niveles, cantEntradas)
	if err != nil {
		return 0, nroPagina, err
	}
	log.Printf("PID: %d - OBTENER MARCO - Página: %d - Marco: %d", pid, nroPagina, marco)

	AgregarATLB(pid, nroPagina, marco)
	return marco*tamPagina + desplazamiento, nroPagina, nil
}

func SolicitarMarcoAMemoria(pid, pagina, niveles, entradas int) (int, error) {
	url := fmt.Sprintf("http://%s:%d/get-frame", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{
		"pid":      pid,
		"pagina":   pagina,
		"niveles":  niveles,
		"entradas": entradas,
	})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	var data map[string]int
	err = json.NewDecoder(resp.Body).Decode(&data)
	if err != nil {
		return 0, err
	}
	return data["marco"], nil
}

func AgregarATLB(pid, pagina, marco int) {
	tlbMu.Lock()
	defer tlbMu.Unlock()

	entrada := EntradaTLB{PID: pid, Pagina: pagina, Marco: marco, Timestamp: time.Now()}
	if len(tlb) < config.TLBEntries {
		tlb = append(tlb, entrada)
		return
	}

	indice := 0
	if config.TLBReplacement == "LRU" {
		menor := time.Now()
		for i, e := range tlb {
			if e.Timestamp.Before(menor) {
				indice = i
				menor = e.Timestamp
			}
		}
	}
	tlb[indice] = entrada
}

func LimpiarTLBPorPID(pid int) {
	tlbMu.Lock()
	defer tlbMu.Unlock()
	nuevaTLB := []EntradaTLB{}
	for _, e := range tlb {
		if e.PID != pid {
			nuevaTLB = append(nuevaTLB, e)
		}
	}
	tlb = nuevaTLB
}

func LeerMemoria(pid, dirFisica, tam int) string {
	url := fmt.Sprintf("http://%s:%d/read", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"size": tam,
	})
	resp, _ := http.Post(url, "application/json", bytes.NewBuffer(body))
	defer resp.Body.Close()

	var result map[string]string
	json.NewDecoder(resp.Body).Decode(&result)
	return result["data"]
}

func EscribirEnMemoria(pid, dirFisica int, data string) {
	url := fmt.Sprintf("http://%s:%d/write", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"data": data,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}

func EnviarSyscallAlKernel(ctx ContextoEjecucion, instr *Instruccion) {
	url := fmt.Sprintf("http://%s:%d/syscall", config.IPKernel, config.PuertoKernel)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":         ctx.PID,
		"pc":          ctx.PC,
		"instruccion": instr.Tipo,
		"args":        instr,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}


func EnviarInterrupcionAlKernel(ctx ContextoEjecucion) {
	url := fmt.Sprintf("http://%s:%d/interrupt", config.IPKernel, config.PuertoKernel)
	body, _ := json.Marshal(map[string]int{
		"pid": ctx.PID,
		"pc":  ctx.PC,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
	log.Printf("## Llega interrupción al puerto Interrupt")
}

func BuscarEnCache(pid, pagina int) (string, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	for i := range cache {
		if cache[i].PID == pid && cache[i].Pagina == pagina {
			cache[i].Referencia = true
			log.Printf("PID: %d - Cache Hit - Pagina: %d", pid, pagina)
			return cache[i].Contenido, true
		}
	}
	log.Printf("PID: %d - Cache Miss - Pagina: %d", pid, pagina)
	return "", false
}

func AgregarACache(pid, pagina int, contenido string, modificado bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	entrada := EntradaCache{
		PID:        pid,
		Pagina:     pagina,
		Contenido:  contenido,
		Modificado: modificado,
		Referencia: true,
	}

	if len(cache) < config.CacheEntries {
		cache = append(cache, entrada)
		log.Printf("PID: %d - Cache Add - Pagina: %d", pid, pagina)
		return
	}

	for {
		v := &cache[punteroClock]
		if config.CacheReplacement == "CLOCK" {
			if !v.Referencia {
				cache[punteroClock] = entrada
				log.Printf("PID: %d - Cache Add - Pagina: %d", pid, pagina)
				punteroClock = (punteroClock + 1) % config.CacheEntries
				return
			}
			v.Referencia = false
		} else if config.CacheReplacement == "CLOCK-M" {
			if !v.Referencia && !v.Modificado {
				cache[punteroClock] = entrada
				log.Printf("PID: %d - Cache Add - Pagina: %d", pid, pagina)
				punteroClock = (punteroClock + 1) % config.CacheEntries
				return
			}
			v.Referencia = false
		}

		punteroClock = (punteroClock + 1) % config.CacheEntries
	}
}

func LimpiarCachePorPID(pid int) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	var nuevaCache []EntradaCache
	for _, e := range cache {
		if e.PID != pid {
			nuevaCache = append(nuevaCache, e)
		} else if e.Modificado {
			// Simula actualización en Memoria
			log.Printf("PID: %d - Memory Update - Página: %d - Frame: ?", e.PID, e.Pagina)
		}
	}
	cache = nuevaCache
}

func ConfigurarLogger(identificador string) {
	nombreArchivo := fmt.Sprintf("cpu_%s.log", identificador)

	logFile, err := os.OpenFile(nombreArchivo, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		log.Fatalf("Error al configurar el logger para CPU %s: %v", identificador, err)
	}

	multiWriter := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(multiWriter)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.Printf("Logger configurado correctamente para CPU '%s'", identificador)
}
