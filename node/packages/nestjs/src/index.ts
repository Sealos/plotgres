import {
  type DynamicModule,
  Inject,
  Injectable,
  Module,
  type ModuleMetadata,
  type OnApplicationShutdown,
  type OnModuleInit,
  type Provider,
} from "@nestjs/common";
import { HttpAdapterHost } from "@nestjs/core";
import { plotgres as start, type Plotgres, type PlotgresOptions } from "@plotgres/core";

export type { LogEntry, PlotgresOptions } from "@plotgres/core";

const optionsToken = Symbol("options of Plotgres");

export interface PlotgresAsyncOptions extends Pick<ModuleMetadata, "imports"> {
  /** What `useFactory` gets, for example `ConfigService`. */
  inject?: NonNullable<Extract<Provider, { useFactory: unknown }>["inject"]>;
  // oxlint-disable-next-line typescript/no-explicit-any -- As NestJS does: they depend on `inject`.
  useFactory: (...parameters: any[]) => PlotgresOptions | Promise<PlotgresOptions>;
}

interface ExpressRequest {
  ip?: string;
  app: { get: (name: string) => unknown };
}

/** Answers what is below the path of publicUrl, waits for Plotgres at the start, and closes it with the application. */
@Injectable()
export class PlotgresService implements OnModuleInit, OnApplicationShutdown {
  readonly #plotgres: Plotgres;

  constructor(
    @Inject(optionsToken) options: PlotgresOptions,
    @Inject(HttpAdapterHost) { httpAdapter }: HttpAdapterHost,
  ) {
    if (httpAdapter.getType() !== "express") {
      throw new Error("@plotgres/nestjs needs NestJS on Express. With Fastify, register @plotgres/fastify in main.ts.");
    }
    this.#plotgres = start(options);
    const { answer } = this.#plotgres;
    // Here and not as a middleware of the module, because NestJS adds its body parsers before those.
    httpAdapter.use(
      (
        request: Parameters<typeof answer>[0] & ExpressRequest,
        response: Parameters<typeof answer>[1],
        next: () => void,
      ) => {
        // With `true`, Express believes whatever the client wrote, so then Plotgres asks PLOTGRES_TRUSTED_PROXIES.
        answer(request, response, {
          next,
          clientAddress: request.app.get("trust proxy") === true ? undefined : request.ip,
        });
      },
    );
  }

  onModuleInit(): Promise<void> {
    return this.#plotgres.ready();
  }

  /** NestJS calls it for `app.close()`, and for signals if the application has `app.enableShutdownHooks()`. */
  onApplicationShutdown(): Promise<void> {
    return this.#plotgres.close();
  }
}

/** Plotgres as a module: `imports: [PlotgresModule.forRoot()]`. */
@Module({})
// oxlint-disable-next-line typescript/no-extraneous-class -- As every module of NestJS with options.
export class PlotgresModule {
  static forRoot(options: PlotgresOptions = {}): DynamicModule {
    return {
      module: PlotgresModule,
      providers: [{ provide: optionsToken, useValue: options }, PlotgresService],
      exports: [PlotgresService],
    };
  }

  static forRootAsync({ imports = [], inject = [], useFactory }: PlotgresAsyncOptions): DynamicModule {
    return {
      module: PlotgresModule,
      imports,
      providers: [{ provide: optionsToken, inject, useFactory }, PlotgresService],
      exports: [PlotgresService],
    };
  }
}
