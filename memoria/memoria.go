package main

import (
	"net/http"

	"github.com/sisoputnfrba/tp-golang/memoria/utils"
)

func main() {
	// Inicializar Configuracion

	//utils.ConfigurarLogger()

	// Solicitudes de Kernel
	http.HandleFunc("/inicializar-proceso", utils.InicializarProceso)

	http.HandleFunc("/obtener-datos-memoria", utils.ObtenerDatosMemoria)

	//Instrucciones (CPU)
	http.HandleFunc("/pedir-instruccion", utils.RecibirSolicitudDeIntruccionDeCPU)

	//Traduccio de Direcciones (Indice de entradas a marco) (CPU)
	http.HandleFunc("/obtener-marco", utils.DevolverMarcoPorIndice)

	//Operaciones en Bytes (CPU)
	http.HandleFunc("/leer-direccion-fisica", utils.LeerDireccionFisica)
	http.HandleFunc("/escribir-direccion-fisica", utils.EscribirDireccionFisica)

	//Operaciones en Paginas Completas (CPU)
	http.HandleFunc("/leer-pagina-completa", utils.LeerPagina)
	http.HandleFunc("/escribir-pagina-completa", utils.EscribirPagina)

	//Memoria SWAP (kernel)
	http.HandleFunc("/suspender-proceso", utils.SuspenderProceso)
	http.HandleFunc("/des-suspender-proceso", utils.DesSuspenderProceso)

	//Archivo DUMP (Kernel)
	http.HandleFunc("/realizar-dump", utils.MemoryDump)

	//Finalizar Proceso (Kernel)
	http.HandleFunc("/finalizar-proceso", utils.FinalizarProceso)

	utils.IniciarServidor()
}
