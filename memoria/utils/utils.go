package utils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"

	"net/http"
	"os"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/memoria/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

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
	for i := 0; i < globals.TotalFrames; i++ {
		if !globals.BitmapMarcos[i] {
			globals.BitmapMarcos[i] = true
			return i, true
		}
	}
	return -1, false
}

func LiberarMarco(n int) error {
	if n < 0 || n >= globals.TotalFrames {
		return fmt.Errorf("marco fuera de rango: %d", n)
	}
	if !globals.BitmapMarcos[n] {
		return fmt.Errorf("el marco %d ya estaba libre", n)
	}
	globals.BitmapMarcos[n] = false
	return nil
}

func ContarMarcosLibres() int {
	libres := 0
	for i := 0; i < len(globals.BitmapMarcos); i++ {
		if !globals.BitmapMarcos[i] {
			libres++
		}
	}
	return libres
}

//----

// Funcion que dado un pid, cree una nueva tabla raiz (nivel 1) para ese proceso y coloque todo en el map tablasDeMemoria.
// func InicializarTablaRaiz(pid int, tablasDeMemoria map[int]*globals.TablaPorProceso) {
// 	tablaRaiz := make(globals.TablaNivel)

// 	tablasDeMemoria[pid] = &globals.TablaPorProceso{
// 		TablaRaiz: tablaRaiz,
// 	}

// 	// El log se puede hacer acá o en la función que llame a esta
// }

func InicializarProceso(w http.ResponseWriter, r *http.Request) {
	var info globals.InfoProceso

	if err := json.NewDecoder(r.Body).Decode(&info); err != nil {
		log.Printf("Error al decodificar JSON de inicialización: %s", err)
		http.Error(w, "Error al decodificar JSON", http.StatusBadRequest)
		return
	}

	ok := InicializarProcesoEnMemoria(info)
	if !ok {
		http.Error(w, "NO_OK", http.StatusConflict) // 409 indica "conflicto de recursos"
		return
	}

	log.Printf("Proceso PID %d inicializado correctamente en memoria", info.Pcb.Pid)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// InicializarProcesoEnMemoria realiza toda la logica de reserva de marcos, subtablas, etc.
func InicializarProcesoEnMemoria(info globals.InfoProceso) bool {
	pid := info.Pcb.Pid
	tamanio := info.Tamanio

	paginasNecesarias, err := CalcularMarcosNecesarios(tamanio, globals.ClientConfig.PageSize)
	if err != nil {
		log.Printf("Error al calcular paginas: %s", err)
		return false
	}
	marcosLibres := ContarMarcosLibres()

	if marcosLibres < paginasNecesarias {
		log.Printf("[PID %d] No hay marcos suficientes: necesita %d, hay %d", pid, paginasNecesarias, marcosLibres)
		return false
	}

	tablaRaiz := make(globals.TablaNivel)

	for pagina := 0; pagina < paginasNecesarias; pagina++ {
		marco, ok := ReservarMarcoLibre()
		if !ok {
			log.Printf("[PID %d] Error asignando marco para página %d", pid, pagina)
			return false
		}

		indices := CalcularIndicesJerarquicos(pagina)

		err := AsignarPagina(tablaRaiz, indices, marco)
		if err != nil {
			log.Printf("[PID %d] Error en tabla jerárquica: %v", pid, err)
			return false
		}
	}

	globals.TablasDeMemoria[pid] = &globals.TablaPorProceso{
		TablaRaiz:      tablaRaiz,
		PaginasTotales: paginasNecesarias,
		PaginasEnSwap:  make(map[int]int),
	}

	return true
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

func CalcularIndicesJerarquicos(pagina int) []int {
	niveles := globals.ClientConfig.NumberOfLevels  // cantidad de niveles
	entradas := globals.ClientConfig.EntriesPerPage // entradas por tabla

	indices := make([]int, niveles) // slice para almacenar los indices

	// Recorremos desde el ultimo nivel hacia el primero
	for i := niveles - 1; i >= 0; i-- {
		indices[i] = pagina % entradas // calculamos el indice para este nivel
		pagina = pagina / entradas     // pasamos al nivel superior
	}

	return indices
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

// func InicializarTablaProceso(pid int) {
// 	tabla := make(TablaNivel)

// 	tablasDeMemoria[pid] = &TablaPorProceso{
// 		TablaRaiz: tabla,
// 	}
// 	log.Printf("[PID %d] Tabla raíz de páginas inicializada", pid)
// }

// // AsignarPagina recorre las tablas de páginas del proceso siguiendo los índices por nivel,
// // creando subtablas en el camino si no existen, hasta llegar al último nivel donde
// // se asigna el marco físico que corresponde a la página lógica solicitada.
// func AsignarPagina(proceso *Proceso, indices []int, marco int) error {
// 	if len(indices) != globals.ClientConfig.NumberOfLevels {
// 		return fmt.Errorf("cantidad incorrecta de niveles: se esperaban %d, se recibieron %d", globals.ClientConfig.NumberOfLevels, len(indices))
// 	}

// 	tabla := proceso.TablaDePaginas

// 	for i := 0; i < len(indices); i++ {
// 		indice := indices[i]
// 		entrada, existe := tabla[indice]

// 		if !existe {
// 			entrada = &EntradaTabla{}
// 			tabla[indice] = entrada
// 			log.Printf("[PID %d] Creando entrada vacía en nivel %d, índice %d", proceso.Pcb.Pid, i+1, indice)
// 		}

// 		if i == len(indices)-1 {
// 			// Último nivel: asignar el marco
// 			entrada.Presente = true
// 			entrada.Marco = marco
// 			entrada.Subtabla = nil
// 			log.Printf("[PID %d] Asignado marco %d a entrada final en índice %d", proceso.Pcb.Pid, marco, indice)
// 		} else {
// 			// Niveles intermedios: avanzar a subtabla (crear si es nil)
// 			if entrada.Subtabla == nil {
// 				entrada.Subtabla = make(TablaNivel)
// 				log.Printf("[PID %d] Creada subtabla para nivel %d en índice %d", proceso.Pcb.Pid, i+1, indice)
// 			}
// 			tabla = entrada.Subtabla
// 		}
// 	}

// 	return nil
// }

// func InicializarProceso(infoProceso InfoProceso, config globals.Config) Proceso {
// 	numPaginas := (infoProceso.Tamanio + config.PageSize - 1) / config.PageSize // Redondea hacia arriba para obtener el número total de páginas
// 	tabla := crearTabla(1, config.NumberOfLevels, config.EntriesPerPage)

// 	proceso := Proceso{
// 		Pcb:            infoProceso.Pcb,
// 		Tamanio:        infoProceso.Tamanio,
// 		Path:           infoProceso.Path,
// 		TablaDePaginas: tabla,
// 		PaginasTotales: numPaginas,
// 		PaginasEnSwap:  make(map[int]int),
// 	}
// 	return proceso
// }

// func crearTabla(nivelActual, nivelMax, entradas int) *TablaNivel {
// 	tabla := make(TablaNivel, entradas)
// 	for i := 0; i < entradas; i++ {
// 		if nivelActual < nivelMax {
// 			tabla[i] = EntradaTabla{
// 				Presente: false,
// 				Subtabla: crearTabla(nivelActual+1, nivelMax, entradas),
// 			}
// 		} else {
// 			tabla[i] = EntradaTabla{
// 				Presente: false,
// 				Marco:    -1,
// 				Subtabla: nil,
// 			}
// 		}
// 	}
// 	return &tabla
// }
//===========Memoria Sistema=========================

func LeerInstruccionesProceso(w http.ResponseWriter, r *http.Request) {
	var infoProceso globals.Proceso

	if err := json.NewDecoder(r.Body).Decode(&infoProceso); err != nil {
		log.Printf("Error al decodificar handshake: %s", err)
		http.Error(w, "Error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Abrir el archivo recibido
	file, err := os.Open(infoProceso.Path)
	if err != nil {
		log.Printf("Error al abrir archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "No se pudo abrir el archivo", http.StatusInternalServerError)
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
		http.Error(w, "Error al leer el archivo", http.StatusInternalServerError)
		return
	}

	// Guardar instrucciones en la matriz global
	globals.InstruccionesProcesos[infoProceso.Pcb.Pid] = instrucciones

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
		http.Error(w, "Formato inválido", http.StatusBadRequest)
		return
	}

	instrucciones, ok := globals.InstruccionesProcesos[peticion.Pid]
	if !ok {
		// Si el PID no existe en la matriz, responde con error(404)
		http.Error(w, "PID no encontrado", http.StatusNotFound)
		return
	}

	if peticion.NroInstruccion < 0 || peticion.NroInstruccion >= len(instrucciones) {
		// Si el número de instrucción está fuera de rango, responde con error(400)
		http.Error(w, "Número de instrucción fuera de rango", http.StatusBadRequest)
		return
	}

	// Si todo está bien, devuelve la instrucción solicitada
	instruccion := instrucciones[peticion.NroInstruccion]

	// Responde con la instrucción en formato JSON
	resp := map[string]string{"instruccion": instruccion}
	json.NewEncoder(w).Encode(resp)

	log.Printf("PID %d solicitó instrucción %d: %s", peticion.Pid, peticion.NroInstruccion, instruccion)
}

func ObtenerEspacioLibre(w http.ResponseWriter, r *http.Request) {
	espacioLibre := 2048 // valor fijo mock
	// implementar la lógica para calcular el espacio libre real
	resp := map[string]int{"espacioLibre": espacioLibre}
	json.NewEncoder(w).Encode(resp)
}

//========== Otros ===================================

func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsMemoria.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

func IniciarServidor() {
	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("config/configMemoria.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	log.Printf("Memoria iniciado ")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortMemory), mux)

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
}
