package utils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"encoding/binary"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/sisoputnfrba/tp-golang/memoria/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

// --- Inicialización del Proceso ---
func InicializarProceso(w http.ResponseWriter, r *http.Request) {
	var info globals.InfoProceso

	if err := json.NewDecoder(r.Body).Decode(&info); err != nil {
		log.Printf("error al decodificar JSON de inicialización: %s", err)
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	ok := InicializarProcesoEnMemoria(info)
	if !ok {
		http.Error(w, "NO_OK", http.StatusConflict) // 409 indica "conflicto de recursos"
		return
	}

	log.Printf("proceso PID %d inicializado correctamente en memoria", info.Pcb.Pid)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// InicializarProcesoEnMemoria realiza toda la logica de reserva de marcos, subtablas, etc.
func InicializarProcesoEnMemoria(info globals.InfoProceso) bool {
    // Validacion: asegurar estructuras inicializadas
    if globals.MemoriaFisica == nil || globals.TotalFrames == 0 || len(globals.BitmapMarcos) == 0 {
        log.Printf("[PID %d] estructuras de memoria no inicializadas", info.Pcb.Pid)
        return false
    }
    pid := info.Pcb.Pid
    tamanio := info.Tamanio

    paginasNecesarias, err := CalcularMarcosNecesarios(tamanio, globals.ClientConfig.PageSize)
    if err != nil {
        log.Printf("error al calcular paginas: %s", err)
        return false
    }
    marcosLibres := ContarMarcosLibres()

    if marcosLibres < paginasNecesarias {
        log.Printf("[PID %d] no hay marcos suficientes: necesita %d, hay %d", pid, paginasNecesarias, marcosLibres)
        return false
    }

    tablaRaiz := make(globals.TablaNivel)
    marcosReservados := make([]int, 0, paginasNecesarias)

    for pagina := 0; pagina < paginasNecesarias; pagina++ {
        marco, ok := ReservarMarcoLibre()
        if !ok {
            log.Printf("[PID %d] no se pudo reservar marco para pagina %d", pid, pagina)
            LiberarMarcos(marcosReservados)
            return false
        }

        if pagina >= len(info.IndicesPorPagina) {
            log.Printf("[PID %d] no hay indices suficientes para pagina %d", pid, pagina)
            LiberarMarcos(marcosReservados)
            return false
        }
        indices := info.IndicesPorPagina[pagina]

        err = AsignarPagina(tablaRaiz, indices, marco)
        if err != nil {
            log.Printf("[PID %d] Error al asignar pagina %d: %s", pid, pagina, err)
            LiberarMarcos(marcosReservados)
            return false
        }
        marcosReservados = append(marcosReservados, marco)
        log.Printf("[PID %d] asignada pagina %d al marco %d", pid, pagina, marco)
    }

	globals.MutexTablasDeMemoria.Lock()
    globals.TablasDeMemoria[pid] = &globals.TablaPorProceso{
        TablaRaiz:      tablaRaiz,
        PaginasTotales: paginasNecesarias,
    }
	globals.MutexTablasDeMemoria.Unlock()

    return true
}


// Dividir la memoria en marcos

// devuelve una porcion de memoria correspondiente al marco dado
func ObtenerMarco(n int) ([]byte, error) {
	if n < 0 || n >= globals.TotalFrames {
		return nil, fmt.Errorf("marco fuera de rango: %d", n)
	}

	inicio := n * globals.ClientConfig.PageSize
	fin := inicio + globals.ClientConfig.PageSize

	return globals.MemoriaFisica[inicio:fin], nil
}

func ReservarMarcoLibre() (int, bool) {
	globals.MutexMemoriaFisica.Lock()
    defer globals.MutexMemoriaFisica.Unlock()
	for i := 0; i < globals.TotalFrames; i++ {
		if !globals.BitmapMarcos[i] {
			globals.BitmapMarcos[i] = true
			return i, true
		}
	}
	return -1, false
}

func LiberarMarco(n int) error {
	globals.MutexMemoriaFisica.Lock()
    defer globals.MutexMemoriaFisica.Unlock()
	if n < 0 || n >= globals.TotalFrames {
		return fmt.Errorf("marco fuera de rango: %d", n)
	}
	if !globals.BitmapMarcos[n] {
		return fmt.Errorf("el marco %d ya estaba libre", n)
	}
	globals.BitmapMarcos[n] = false
	return nil
}

func LiberarMarcos(marcos []int) bool{
    for _, m := range marcos {
        err := LiberarMarco(m)
        if err != nil {
            log.Printf("error al liberar marco %d: %s", m, err)
        }
    }
	return true
}

func ContarMarcosLibres() int {
	libres := 0
	globals.MutexMemoriaFisica.Lock()
    defer globals.MutexMemoriaFisica.Unlock()
	for i := 0; i < len(globals.BitmapMarcos); i++ {
		if !globals.BitmapMarcos[i] {
			libres++
		}
	}
	return libres
}

// AsignarPagina recorre (o crea) las subtablas necesarias para una pagina logica
// y asigna el marco fisico al ultimo nivel.
//
// tabla: tabla raiz del proceso
// indices: slice de indices jerarquicos (uno por nivel)
// marco: numero de marco a asignar
//
// Retorna error si ocurre algun problema en la asignacion.
func AsignarPagina(tabla globals.TablaNivel, indices []int, marco int) error {
	niveles := len(indices)

	// Recorremos todos los niveles excepto el ultimo
	for i := 0; i < niveles-1; i++ {
		indice := indices[i]

		// Si no existe la entrada en este nivel, la creamos
		if _, ok := tabla[indice]; !ok {
			tabla[indice] = &globals.EntradaTabla{
				Presente: true,
				Subtabla: &globals.TablaNivel{},
			}
		}

		entrada := tabla[indice]

		// Si ya existe pero no tiene subtabla (error de estructura)
		if entrada.Subtabla == nil {
			return fmt.Errorf("estructura invalida: nivel intermedio sin subtabla en indice %d", indice)
		}

		// Bajamos un nivel
		tabla = *entrada.Subtabla
	}

	// Ultimo nivel: asignamos el marco
	indiceFinal := indices[niveles-1]

	// Si no existe la entrada, la creamos
	if _, ok := tabla[indiceFinal]; !ok {
		tabla[indiceFinal] = &globals.EntradaTabla{}
	}

	tabla[indiceFinal].Presente = true
	tabla[indiceFinal].Marco = marco
	tabla[indiceFinal].Subtabla = nil

	return nil
}

func ObtenerMarcoFisico(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid     int   `json:"pid"`
		Indices []int `json:"indices"`
	}

	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		http.Error(w, "error de formato", http.StatusBadRequest)
		return
	}

	marco, err := ObtenerMarcoDesdeIndices(peticion.Pid, peticion.Indices)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	resp := map[string]int{"marco": marco}
	json.NewEncoder(w).Encode(resp)

	log.Printf("PID %d - marco obtenido desde índices %v: %d", peticion.Pid, peticion.Indices, marco)
}

// ObtenerMarcoDesdeIndices recibe un PID y un slice de indices jerarquicos
// y devuelve el marco fisico correspondiente a esos indices.
func ObtenerMarcoDesdeIndices(pid int, indices []int) (int, error) {
	globals.MutexTablasDeMemoria.RLock()
    proceso, ok := globals.TablasDeMemoria[pid]
    globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		return -1, fmt.Errorf("no se encontró el proceso con PID %d", pid)
	}

	tabla := proceso.TablaRaiz

	for i := 0; i < len(indices); i++ {
		indice := indices[i]
		entrada, ok := tabla[indice]

		if !ok || !entrada.Presente {
			return -1, fmt.Errorf("entrada no presente en nivel %d, índice %d", i, indice)
		}

		if i == len(indices)-1 {
			return entrada.Marco, nil
		}

		if entrada.Subtabla == nil {
			return -1, fmt.Errorf("subtabla faltante en nivel %d", i)
		}

		tabla = *entrada.Subtabla
	}

	return -1, fmt.Errorf("no se pudo obtener el marco")
}

func ObtenerMarcosDeProceso(pid int) ([]int, error) {
	globals.MutexTablasDeMemoria.RLock()
	proceso, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()

	if !ok {
		return nil, fmt.Errorf("proceso con PID %d no encontrado", pid)
	}

	marcos := recorrerTabla(proceso.TablaRaiz)

	if len(marcos) == 0 {
		return nil, fmt.Errorf("no se encontraron marcos para el proceso con PID %d", pid)
	}

	return marcos, nil
}

func recorrerTabla(tabla globals.TablaNivel) []int {
	marcos := []int{}

	for _, entrada := range tabla {
		if entrada.Presente {
			marcos = append(marcos, entrada.Marco)
		}
		if entrada.Subtabla != nil {
			subMarcos := recorrerTabla(*entrada.Subtabla)
			marcos = append(marcos, subMarcos...)
		}
	}

	return marcos
}

func CalcularMarcosNecesarios(tamanio int, pageSize int) (int, error) {
	if tamanio <= 0 {
		return 0, fmt.Errorf("el tamanio del proceso no puede ser menor o igual a 0: %d", tamanio)
	}
	if pageSize <= 0 {
		return 0, fmt.Errorf("el tamanio de pagina debe ser mayor a 0: %d", pageSize)
	}

	if tamanio%pageSize == 0 {
		return tamanio / pageSize, nil
	}
	return tamanio/pageSize + 1, nil
}

// --- Suspensión del Proceso ---
func SuspenderProceso(w http.ResponseWriter, r *http.Request) {
    var pid int

    if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
        log.Printf("error al decodificar JSON de suspensión: %s", err)
        http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
        return
    }

    // Verificar si el proceso existe en la memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
    if !ok {
        log.Printf("proceso PID %d no encontrado para suspensión", pid)
        http.Error(w, "proceso no encontrado", http.StatusNotFound)
        return
    }

    // Guardar el proceso en SWAP primero para no perder datos
    err := GuardarProcesoEnSwap(pid)
	if err != nil {
    	log.Printf("error al guardar el proceso PID %d en SWAP: %s", pid, err)
    	http.Error(w, "error al guardar en SWAP", http.StatusInternalServerError)
    	return
	}


    // Luego liberar la memoria
	if err := LiberarMemoriaFisica(pid); err != nil {
		log.Printf("error al liberar memoria del proceso PID %d: %s", pid, err)
		http.Error(w, "error al liberar memoria", http.StatusInternalServerError)
		return
	}


    log.Printf("Proceso PID %d suspendido correctamente", pid)
    w.WriteHeader(http.StatusOK)
}

func LiberarMemoriaFisica(pid int) error {
	marcos, err := ObtenerMarcosDeProceso(pid)

	if err != nil {
		return fmt.Errorf("error al obtener marcos del proceso PID %d: %s", pid, err)
	}

	ok := LiberarMarcos(marcos)
	if !ok {
		return fmt.Errorf("error al liberar uno o más marcos del proceso PID %d", pid)
	}

	paginasTotales := globals.TablasDeMemoria[pid].PaginasTotales
	if len(marcos) != paginasTotales {
		return fmt.Errorf("no se liberaron todos los marcos del proceso PID %d, se liberaron %d de %d", pid, len(marcos), paginasTotales)
	}

	log.Printf("memoria liberada para el proceso PID %d", pid)
	
	return nil
}

// --- Des-Suspensión del Proceso ---
func DesSuspenderProceso(w http.ResponseWriter, r *http.Request) {
	var infoProceso globals.Proceso

	if err := json.NewDecoder(r.Body).Decode(&infoProceso); err != nil {
		log.Printf("error al decodificar JSON de des-suspensión: %s", err)
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	pid := infoProceso.Pcb.Pid
	
	// Verificar si el proceso ya está en memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if ok {
		log.Printf("proceso PID %d ya está en memoria, no se puede des-suspender", pid)
		http.Error(w, "proceso ya en memoria", http.StatusConflict)
		return
	}

	// Cargar el proceso desde SWAP
	if err := CargarProcesoDesdeSwap(infoProceso); err != nil {
		log.Printf("error al cargar el proceso PID %d desde SWAP", pid)
		http.Error(w, "error al cargar desde SWAP", http.StatusInternalServerError)
		return
	}

	log.Printf("Proceso PID %d des-suspendido correctamente", pid)
	w.WriteHeader(http.StatusOK)
}


// --- Finalización del Proceso ---
func FinalizarProceso(w http.ResponseWriter, r *http.Request) {
	var pid int

	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		log.Printf("error al decodificar JSON de finalización: %s", err)
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Verificar si el proceso existe en la memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		log.Printf("proceso PID %d no encontrado para finalización", pid)
		http.Error(w, "proceso no encontrado", http.StatusNotFound)
		return
	}

	// Liberar la memoria del proceso
	if err := LiberarMemoriaFisica(pid); err != nil {
    	log.Printf("error al liberar memoria del proceso PID %d: %s", pid, err)
    	http.Error(w, "error al liberar memoria", http.StatusInternalServerError)
    	return
	}

	if err := LiberarMemoriaSwap(pid); err != nil {
		log.Printf("error al liberar memoria en SWAP del proceso PID %d: %s", pid, err)
		http.Error(w, "error al liberar memoria en SWAP", http.StatusInternalServerError)
		return
	}

	// Eliminar el proceso de la tabla de memoria
	globals.MutexTablasDeMemoria.Lock()
	delete(globals.TablasDeMemoria, pid)
	globals.MutexTablasDeMemoria.Unlock()

	log.Printf("Proceso PID %d finalizado correctamente", pid)
	w.WriteHeader(http.StatusOK)
}


//===========Memoria Sistema=========================


//Leer archivo de pseudocodigo, se recibe un Handshake desde kernell
func LeerInstruccionesProceso(w http.ResponseWriter, r *http.Request) {
	var infoProceso globals.InfoInstruccionesProceso

	if err := json.NewDecoder(r.Body).Decode(&infoProceso); err != nil {
		log.Printf("Error al decodificar handshake: %s", err)
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Abrir el archivo recibido
	file, err := os.Open(infoProceso.Path)

	if err != nil {
		log.Printf("error al abrir archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "no se pudo abrir el archivo", http.StatusInternalServerError)
		return
	}

	defer file.Close()

	// Leer línea por línea
	var instrucciones []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		instrucciones = append(instrucciones, scanner.Text())
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error al leer archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "error al leer el archivo", http.StatusInternalServerError)
		return
	}

	// Guardar instrucciones en la matriz global
	globals.MutexInstruccionesPorProceso.Lock()
	globals.InstruccionesPorProceso[infoProceso.Pcb.Pid] = instrucciones
	globals.MutexInstruccionesPorProceso.Unlock()

	//log de proceso creado
	log.Printf("Archivo cargado: PID %d, %d instrucciones", infoProceso.Pcb.Pid, len(instrucciones))

	w.WriteHeader(http.StatusOK)
}

func RecibirSolicitudDeIntruccionDeCPU(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid            int `json:"pid"`
		NroInstruccion int `json:"nroInstruccion"`
	}

	// Decodificar el JSON recibido
	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		// Si el JSON no es válido o falta algún campo, responde con error(400)
		http.Error(w, "formato inválido", http.StatusBadRequest)
		return
	}

	globals.MutexInstruccionesPorProceso.RLock()
	instrucciones, ok := globals.InstruccionesPorProceso[peticion.Pid]
	globals.MutexInstruccionesPorProceso.RUnlock()
	
	if !ok {
		// Si el PID no existe en la matriz, responde con error(404)
		http.Error(w, "PID no encontrado", http.StatusNotFound)
		return
	}

	if peticion.NroInstruccion < 0 || peticion.NroInstruccion >= len(instrucciones) {
		// Si el número de instrucción está fuera de rango, responde con error(400)
		http.Error(w, "número de instrucción fuera de rango", http.StatusBadRequest)
		return
	}

	// Si todo está bien, devuelve la instrucción solicitada
	instruccion := instrucciones[peticion.NroInstruccion]

	// Responde con la instrucción en formato JSON
	resp := map[string]string{"instruccion": instruccion}
	json.NewEncoder(w).Encode(resp)

	log.Printf("PID %d solicitó instrucción %d: %s", peticion.Pid, peticion.NroInstruccion, instruccion)
}

//memoria del usuario
func ObtenerEspacioLibre(w http.ResponseWriter, r *http.Request) {
	//calculamos los marcos libres
	marcosLibres := ContarMarcosLibres()
	tamanioMarco := globals.ClientConfig.PageSize

	//Calculamos el espacio libre en bytes
	espacioLibre := marcosLibres * tamanioMarco

	resp := map[string]int{"espacioLibre": espacioLibre}
	json.NewEncoder(w).Encode(resp)

	log.Printf("Espacio libre consultado: %d bytes (%d marcos)", espacioLibre, marcosLibres)
}
//========== Memoria SWAP ============================

//Guardar un proceso suspendido en SWAP
func GuardarProcesoEnSwap(pid int) error {
	path := globals.ClientConfig.SwapfilePath

	// Abrir o crear el archivo SWAP
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()

	// Verificar si ya está en el mapa
	if ProcesoYaExisteEnSwap(pid) {
		return fmt.Errorf("proceso PID %d ya está en SWAP", pid)
	}

	// Ir al final para obtener posición de inicio (base)
	base, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("error al posicionarse al final del archivo SWAP: %s", err)
	}

	// Escribir metadata y páginas
	if err := EscribirMetaDataEnSwap(file, infoProceso); err != nil {
		return fmt.Errorf("error al escribir metadata en SWAP: %s", err)
	}
	if err := EscribirPaginasSecuencialmente(file, infoProceso); err != nil {
		return fmt.Errorf("error al escribir páginas en SWAP: %s", err)
	}

	// Posición final (límite)
	limite, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return fmt.Errorf("error al obtener la posición final del archivo SWAP: %s", err)
	}

	// Guardar en el mapa de procesos en SWAP
	GuardarEnMapaDeSwap(pid, int(base), int(limite))

	log.Printf("proceso PID %d guardado correctamente en SWAP", pid)
	return nil
}


func ProcesoYaExisteEnSwap(pid int) bool {
	globals.MutexArchivoSwap.Lock() 
	defer globals.MutexArchivoSwap.Unlock()
	_, existe := globals.ProcesosEnSwap[pid]
	return existe
}


func EscribirMetaDataEnSwap(file *os.File, p globals.Proceso) error {
	procSWAP := ConvertirProcesoASWAP(p)
	pathBytes := []byte(p.Path)

	if err := binary.Write(file, binary.LittleEndian, procSWAP); err != nil {
		return err
	}

	if _, err := file.Write(pathBytes); err != nil {
		return err
	}

	return nil
}


func EscribirPaginasSecuencialmente(file *os.File, p globals.Proceso) error {
	for pagina := 0; pagina < p.PaginasTotales; pagina++ {
		if pagina >= len(p.IndicesPorPagina) {
			return fmt.Errorf("no hay indices para la página %d", pagina)
		}
		indices := p.IndicesPorPagina[pagina]

		marco, err := ObtenerMarcoDesdeIndices(p.Pcb.Pid, indices)
		if err != nil {
			return fmt.Errorf("error al obtener marco de la página %d: %w", pagina, err)
		}

		contenidoMarco, err := ObtenerMarco(marco)
		if err != nil {
			return fmt.Errorf("error al obtener contenido del marco %d: %w", marco, err)
		}

		if _, err := file.Write(contenidoMarco); err != nil {
			return fmt.Errorf("error al escribir página %d en SWAP: %w", pagina, err)
		}
	}
	return nil
}

func GuardarEnMapaDeSwap(pid int, base int, limite int) {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	globals.ProcesosEnSwap[pid] = &globals.InfoProcesoSWAP{
		Pid:    pid,
		Base:   base,
		Limite: limite,
	}
}

//Cargar desde SWAP un proceso suspendido
func CargarProcesoDesdeSwap(pid int) error {
	path := globals.ClientConfig.SwapfilePath

	file, err := os.OpenFile(path, os.O_RDWR, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()

	globals.MutexArchivoSwap.Lock()
	proc, ok := globals.ProcesosEnSwap[pid]
	globals.MutexArchivoSwap.Unlock()
	if !ok {
		return fmt.Errorf("proceso PID %d no está en SWAP", pid)
	}

	if _, err := file.Seek(int64(proc.Base), io.SeekStart); err != nil {
		return fmt.Errorf("error al posicionarse en SWAP: %s", err)
	}

	procSWAP, pathStr, err := LeerProcesoSWAPDesdeArchivo(file)
	if err != nil {
		return err
	}

	if err := ReconstruirProcesoDesdeSWAP(file, pid, infoProceso, procSWAP, pathStr); err != nil {
		return err
	}

	LiberarMemoriaSwap(pid)

	log.Printf("Proceso PID %d cargado desde SWAP (fue eliminado del archivo)", pid)
	return nil
}


func LeerProcesoSWAPDesdeArchivo(file *os.File) (globals.ProcesoSWAP, string, error) {
	var procSWAP globals.ProcesoSWAP
	if err := binary.Read(file, binary.LittleEndian, &procSWAP); err != nil {
		return procSWAP, "", fmt.Errorf("error al leer metadata del proceso: %s", err)
	}

	pathBytes := make([]byte, procSWAP.PathLen)
	if _, err := io.ReadFull(file, pathBytes); err != nil {
		return procSWAP, "", fmt.Errorf("error al leer path del proceso: %s", err)
	}

	return procSWAP, string(pathBytes), nil
}

func LeerYColocarPaginasEnMemoria(file *os.File, proceso *globals.Proceso, tablaRaiz globals.TablaNivel) ([]int, error) {
	pageSize := globals.ClientConfig.PageSize
	paginas := proceso.PaginasTotales
	marcosAsignados := make([]int, 0, paginas)

	for i := 0; i < paginas; i++ {
		marco, ok := ReservarMarcoLibre()
		if !ok {
			LiberarMarcos(marcosAsignados)
			return nil, fmt.Errorf("no hay marcos para página %d", i)
		}

		buffer := make([]byte, pageSize)
		if _, err := io.ReadFull(file, buffer); err != nil {
			LiberarMarcos(marcosAsignados)
			return nil, fmt.Errorf("error leyendo página %d: %s", i, err)
		}

		dest, err := ObtenerMarco(marco)
		if err != nil {
			LiberarMarcos(marcosAsignados)
			return nil, fmt.Errorf("error obteniendo marco %d: %s", marco, err)
		}
		copy(dest, buffer)

		if i >= len(proceso.IndicesPorPagina) {
			LiberarMarcos(marcosAsignados)
			return nil, fmt.Errorf("faltan índices para página %d", i)
		}

		if err := AsignarPagina(tablaRaiz, proceso.IndicesPorPagina[i], marco); err != nil {
			LiberarMarcos(marcosAsignados)
			return nil, fmt.Errorf("error al asignar página %d: %s", i, err)
		}

		marcosAsignados = append(marcosAsignados, marco)
	}

	return marcosAsignados, nil
}

func ReconstruirProcesoDesdeSWAP(file *os.File, pid int, infoProceso globals.Proceso, procSWAP globals.ProcesoSWAP, path string) error {
	proceso := ConvertirProcesoDesdeSWAP(procSWAP, path)
	proceso.IndicesPorPagina = infoProceso.IndicesPorPagina
	tablaRaiz := make(globals.TablaNivel)

	marcosAsignados, err := LeerYColocarPaginasEnMemoria(file, &proceso, tablaRaiz)
	if err != nil {
		return err
	}
	log.Printf("Proceso PID %d cargado con %d páginas en memoria", pid, len(marcosAsignados))

	globals.MutexTablasDeMemoria.Lock()
	globals.TablasDeMemoria[pid] = &globals.TablaPorProceso{
		TablaRaiz:      tablaRaiz,
		PaginasTotales: proceso.PaginasTotales,
	}
	globals.MutexTablasDeMemoria.Unlock()

	return nil
}



func LiberarMemoriaSwap(pid int) error {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	proc, ok := globals.ProcesosEnSwap[pid]
	if !ok {
		return fmt.Errorf("proceso PID %d no encontrado en SWAP", pid)
	}

	log.Printf("liberando región SWAP: PID %d, base %d, límite %d", proc.Pid, proc.Base, proc.Limite)
	delete(globals.ProcesosEnSwap, pid)
	
	log.Printf("memoria SWAP liberada para el proceso PID %d", pid)
	return nil
}


func ConvertirProcesoASWAP(infoProceso globals.Proceso) globals.ProcesoSWAP{
	// Convertir PCB a binario
	var pcbSwap globals.PCBSWAP
	pcbSwap.Pid = int32(infoProceso.Pcb.Pid)
	pcbSwap.Pc = int32(infoProceso.Pcb.Pc)
	for i := 0; i < globals.TOTAL_ESTADOS; i++ {
		pcbSwap.Mtiempo[i] = int32(infoProceso.Pcb.Mtiempo[i])
		pcbSwap.Mestado[i] = int32(infoProceso.Pcb.Mestado[i])
	}
	pcbSwap.TiempoEstado = infoProceso.Pcb.TiempoEstado
	pcbSwap.TiempoEntradaEstado = infoProceso.Pcb.TiempoEntradaEstado.UnixNano()


	pathBytes := []byte(infoProceso.Path)
	procesoSWAP := globals.ProcesoSWAP{
		Pcb:        pcbSwap,
		Tamanio:    int32(infoProceso.Tamanio),
		PathLen:    int32(len(pathBytes)),
		PaginasTot: int32(infoProceso.PaginasTotales),
	}

	return procesoSWAP
}

func ConvertirProcesoDesdeSWAP(procSWAP globals.ProcesoSWAP, path string) globals.Proceso {
	// Convertimos el PCB SWAP a PCB normal
	var pcb globals.PCB
	pcb.Pid = int(procSWAP.Pcb.Pid)
	pcb.Pc = int(procSWAP.Pcb.Pc)

	for i := 0; i < globals.TOTAL_ESTADOS; i++ {
		pcb.Mtiempo[i] = int(procSWAP.Pcb.Mtiempo[i])
		pcb.Mestado[i] = int(procSWAP.Pcb.Mestado[i])
	}

	pcb.TiempoEstado = procSWAP.Pcb.TiempoEstado
	pcb.TiempoEntradaEstado = time.Unix(0, procSWAP.Pcb.TiempoEntradaEstado)

	return globals.Proceso{
		Pcb:             pcb,
		Tamanio:         int(procSWAP.Tamanio),
		Path:            path,
		TablaDePaginas:  nil,               // hay que reconstruir aparte
		PaginasTotales:  int(procSWAP.PaginasTot),
		IndicesPorPagina: nil,              // hay que reconstruir aparte, si se encuentra
	}
}
//========== Memory DUMP ============================
//========== Otros ===================================

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsMemoria.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

func InicializarEstructurasMemoria() {
	globals.MemoriaFisica = make([]byte, globals.ClientConfig.MemorySize)
	globals.TotalFrames = globals.ClientConfig.MemorySize / globals.ClientConfig.PageSize
	globals.BitmapMarcos = make([]bool, globals.TotalFrames)
}

func IniciarServidor() {
	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("config/configMemoria.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	// Inicializar estructuras dependientes de la config
	InicializarEstructurasMemoria()

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	mux.HandleFunc("/obtener-marco", ObtenerMarcoFisico)
	log.Printf("Memoria iniciado ")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortMemory), mux)

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
}