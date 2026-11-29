// Package runners holds a replica's docinfer job runners, one per processing profile, looked up by
// the profile's versioned name, over the one docproc dispatcher they share: what a worker runs a
// job through.
//
// [New] takes a [Config]: the working directory the dispatcher works under, docproc's assembled
// run settings, the routes the replica excludes, the stage builder, the opener of docproc's index,
// the content store, the pipelines, and the checkpoint interval. It refuses a working directory
// that doesn't exist or isn't a directory, and opens nothing. [Set.Start], which the lifecycle
// runs at startup once the pipelines have started, empties the working directory's contents,
// never the directory itself, since a process that died left its files there; builds docproc's
// stages from the run settings with the excluded routes, an empty tool Env, and LibreOfficeExec
// set, so every tool, soffice included, runs through the exec runner under the run settings'
// bounds, soffice's its own; logs the stage table, one record per tool and one per route; refuses
// to start while a route not excluded is missing, naming each with the reason its stage row
// gives, since every route not excluded is required; opens the index; builds the dispatcher; and
// builds one docinfer job.Runner per pipeline, each profile's current runner. [Set.Runner] looks
// a profile's current runner up by its versioned name, [Set.Names] lists the names, and
// [Set.Shutdown] closes the index.
//
// [Set.Resolve] returns the runner of a profile whose pipeline sends given prompts, with the
// pipeline's resolved docinfer Profile, as one [Resolved]: the current runner when the prompts
// compose to its own, and otherwise a pipeline the pipelines build over them from the served
// models resolved at startup, listing none again, and a runner over it on the one dispatcher,
// which become the profile's current runner for later resolutions. A runner already returned
// runs on unchanged. [Resolver], built by [NewResolver] over the Set and the [Overrides] the
// composition root gives it, reads the prompts a profile sends now and resolves their runner:
// [Resolver.Attempt] for an attempt start, marking each active override it resolves used, and
// [Resolver.Current] for a read, marking nothing. Each replica resolves on its own, at each
// resolution, with no notification. The package imports no provider and nothing of the
// service's composition root.
package runners
